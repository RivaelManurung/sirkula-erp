import crypto from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import { desc, eq } from "drizzle-orm"
import { Pool } from "pg"
import { db, type DbExecutor } from "@/db"
import { backupLog } from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { writeAuditLog } from "../shared/audit"

// Ordered to satisfy FK dependencies on restore
export const BACKUP_TABLES_ORDER = [
  "company",
  "branch",
  "user",
  "auth_account",
  "verification",
  "session",
  "role",
  "role_permission",
  "user_role",
  "user_branch",
  "accounting_period",
  "doc_counter",
  "doc_record",
  "doc_ledger_event",
  "idempotency_key",
  "app_config",
  "job_record",
  "backup_log",
  "audit_log",
  // F1 Master & Accounting & Inventory
  "warehouse",
  "uom",
  "item_category",
  "tax_code",
  "tax_rate",
  "item",
  "item_uom",
  "item_barcode",
  "payment_term",
  "party",
  "party_address",
  "party_contact",
  "dimension",
  "attachment",
  "account",
  "account_mapping",
  "journal_entry",
  "journal_line",
  "journal_draft",
  "journal_draft_line",
  "opening_ar_ap",
  "batch",
  "serial_number",
  "stock_document",
  "stock_document_line",
  "stock_transfer",
  "stock_transfer_line",
  "stock_ledger",
  "stock_balance",
  "stock_batch_balance",
  "import_batch",
] as const

function deriveKey(passphrase: string, salt: Buffer): Buffer {
  return crypto.scryptSync(passphrase, salt, 32)
}

export function encryptBuffer(plain: Buffer, passphrase: string): Buffer {
  const salt = crypto.randomBytes(16)
  const iv = crypto.randomBytes(12)
  const key = deriveKey(passphrase, salt)
  const cipher = crypto.createCipheriv("aes-256-gcm", key, iv)
  const encrypted = Buffer.concat([cipher.update(plain), cipher.final()])
  const tag = cipher.getAuthTag()
  // Header: "SIRK1" (5) + salt (16) + iv (12) + tag (16) + ciphertext
  return Buffer.concat([Buffer.from("SIRK1", "ascii"), salt, iv, tag, encrypted])
}

export function decryptBuffer(payload: Buffer, passphrase: string): Buffer {
  const magic = payload.subarray(0, 5).toString("ascii")
  if (magic !== "SIRK1") {
    throw new Error("Format berkas backup tidak dikenali.")
  }
  const salt = payload.subarray(5, 21)
  const iv = payload.subarray(21, 33)
  const tag = payload.subarray(33, 49)
  const ciphertext = payload.subarray(49)
  const key = deriveKey(passphrase, salt)
  const decipher = crypto.createDecipheriv("aes-256-gcm", key, iv)
  decipher.setAuthTag(tag)
  return Buffer.concat([decipher.update(ciphertext), decipher.final()])
}

export function getBackupDir(): string {
  const configured = process.env.BACKUP_DIR?.trim()
  const dir = configured
    ? path.resolve(/*turbopackIgnore: true*/ configured)
    : path.join(/*turbopackIgnore: true*/ process.cwd(), "backups")
  fs.mkdirSync(dir, { recursive: true })
  return dir
}

export function getBackupPassphrase(): string {
  const pass = process.env.BACKUP_PASSPHRASE?.trim()
  if (pass) return pass
  if (process.env.NODE_ENV === "production") {
    throw new Error("BACKUP_PASSPHRASE wajib diisi di lingkungan produksi.")
  }
  return "dev_only_backup_passphrase_change_me"
}

export async function createEncryptedBackup(options: {
  connectionString?: string
  passphrase?: string
  backupDir?: string
  actor?: Actor | null
}): Promise<{ id: string; filePath: string; fileName: string; sizeBytes: number; sha256: string }> {
  // Backup hanya butuh hak SELECT (cukup role aplikasi sirkula_app / BACKUP_DATABASE_URL terpisah)
  const url = options.connectionString ?? process.env.BACKUP_DATABASE_URL ?? process.env.DATABASE_URL
  const passphrase = options.passphrase ?? getBackupPassphrase()
  const backupDir = options.backupDir ?? getBackupDir()
  fs.mkdirSync(backupDir, { recursive: true })

  const pool = new Pool({ connectionString: url })
  const snapshot: {
    format: "sirkula-logical-v1"
    createdAt: string
    tables: Record<string, Array<Record<string, unknown>>>
  } = {
    format: "sirkula-logical-v1",
    createdAt: new Date().toISOString(),
    tables: {},
  }

  try {
    for (const table of BACKUP_TABLES_ORDER) {
      const res = await pool.query(`SELECT * FROM "${table}"`)
      snapshot.tables[table] = res.rows as Array<Record<string, unknown>>
    }
  } finally {
    await pool.end()
  }

  const plain = Buffer.from(JSON.stringify(snapshot), "utf8")
  const encrypted = encryptBuffer(plain, passphrase)
  const sha256 = crypto.createHash("sha256").update(encrypted).digest("hex")
  const stamp = new Date().toISOString().replace(/[:.]/g, "-")
  const fileName = `sirkula-backup-${stamp}.sirk.enc`
  const filePath = path.join(backupDir, fileName)
  fs.writeFileSync(filePath, encrypted, { mode: 0o600 })

  const id = `bkp_${crypto.randomUUID()}`
  if (options.actor) {
    await db.insert(backupLog).values({
      id,
      fileName,
      sizeBytes: String(encrypted.length),
      sha256,
      encrypted: true,
      offsiteStatus: process.env.BACKUP_OFFSITE_TARGET ? "siap_sinkron" : "belum_dikonfigurasi",
      status: "success",
      createdBy: options.actor.id,
    })
    await writeAuditLog(db, {
      actorId: options.actor.id,
      actorEmail: options.actor.email,
      action: "system.backup_created",
      entity: "backup_log",
      entityId: id,
      after: { fileName, sizeBytes: encrypted.length, sha256 },
    })
  }

  return { id, filePath, fileName, sizeBytes: encrypted.length, sha256 }
}

/**
 * Restore terenkripsi ke database kosong yang sudah dimigrasi (AC-19).
 */
export async function restoreEncryptedBackup(options: {
  filePath: string
  targetConnectionString: string
  passphrase?: string
}): Promise<{ restoredTables: number; restoredRows: number }> {
  const passphrase = options.passphrase ?? getBackupPassphrase()
  const encrypted = fs.readFileSync(options.filePath)
  const plain = decryptBuffer(encrypted, passphrase)
  const snapshot = JSON.parse(plain.toString("utf8")) as {
    format: string
    tables: Record<string, Array<Record<string, unknown>>>
  }

  if (snapshot.format !== "sirkula-logical-v1") {
    throw new Error("Versi snapshot backup tidak didukung.")
  }

  const pool = new Pool({ connectionString: options.targetConnectionString })
  const client = await pool.connect()
  let restoredRows = 0
  let restoredTables = 0

  try {
    await client.query("BEGIN")
    // Disable append-only triggers only for initial restore into empty DB (migrate role)
    await client.query(`ALTER TABLE "audit_log" DISABLE TRIGGER trg_audit_log_append_only`)
    await client.query(`ALTER TABLE "doc_ledger_event" DISABLE TRIGGER trg_doc_ledger_event_append_only`)
    await client.query(`ALTER TABLE "journal_entry" DISABLE TRIGGER trg_journal_entry_append_only`)
    await client.query(`ALTER TABLE "journal_line" DISABLE TRIGGER trg_journal_line_append_only`)
    await client.query(`ALTER TABLE "stock_ledger" DISABLE TRIGGER trg_stock_ledger_append_only`)

    for (const table of BACKUP_TABLES_ORDER) {
      const rows = snapshot.tables[table] ?? []
      if (rows.length === 0) continue
      restoredTables++
      const cols = Object.keys(rows[0])
      const colList = cols.map((c) => `"${c}"`).join(", ")
      const placeholders = cols.map((_, i) => `$${i + 1}`).join(", ")
      for (const row of rows) {
        const values = cols.map((c) => {
          const val = row[c]
          if (val !== null && typeof val === "object" && !(val instanceof Date)) {
            return JSON.stringify(val)
          }
          return val
        })
        await client.query(
          `INSERT INTO "${table}" (${colList}) VALUES (${placeholders}) ON CONFLICT DO NOTHING`,
          values,
        )
        restoredRows++
      }
    }

    // Trigger deferred check immediately before altering trigger state inside same TX
    await client.query(`SET CONSTRAINTS trg_journal_line_balanced IMMEDIATE`)
    await client.query(`ALTER TABLE "audit_log" ENABLE TRIGGER trg_audit_log_append_only`)
    await client.query(`ALTER TABLE "doc_ledger_event" ENABLE TRIGGER trg_doc_ledger_event_append_only`)
    await client.query(`ALTER TABLE "journal_entry" ENABLE TRIGGER trg_journal_entry_append_only`)
    await client.query(`ALTER TABLE "journal_line" ENABLE TRIGGER trg_journal_line_append_only`)
    await client.query(`ALTER TABLE "stock_ledger" ENABLE TRIGGER trg_stock_ledger_append_only`)
    await client.query("COMMIT")
  } catch (err) {
    await client.query("ROLLBACK")
    throw err
  } finally {
    client.release()
    await pool.end()
  }

  return { restoredTables, restoredRows }
}

export async function listBackupLogs(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "admin_settings:view")
  return executor.select().from(backupLog).orderBy(desc(backupLog.createdAt))
}

export async function markBackupRestoreTested(backupId: string, ok: boolean) {
  await db
    .update(backupLog)
    .set({ restoreTestedAt: new Date(), restoreTestOk: ok })
    .where(eq(backupLog.id, backupId))
}
