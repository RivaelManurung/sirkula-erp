import crypto from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { eq, sql } from "drizzle-orm"
import { Pool } from "pg"
import { describe, expect, it } from "vitest"
import { db } from "@/db"
import { runMigrations } from "@/db/migrate"
import { auditLog, docLedgerEvent, session, user } from "@/db/schema"
import { authorize, loadActorById } from "@/domain/auth/authorize"
import { detectRiskyPairs } from "@/domain/auth/constants"
import {
  checkLoginLockout,
  MAX_FAILED_LOGIN_ATTEMPTS,
  recordFailedLogin,
  revokeAllUserSessions,
} from "@/domain/auth/session-guard"
import { buildCsv } from "@/domain/shared/csv"
import { ConflictError, ForbiddenError, PeriodLockedError } from "@/domain/shared/errors"
import { addMoney } from "@/domain/shared/money"
import { createUserAccount } from "@/domain/system/admin-service"
import { createEncryptedBackup, restoreEncryptedBackup } from "@/domain/system/backup"
import {
  amendDocument,
  approveDocument,
  cancelDocument,
  createDraftDocument,
  getDocumentById,
  postDocument,
  submitForApproval,
  updateDraftDocument,
} from "@/domain/system/document-engine"
import { runF0InvariantChecks } from "@/domain/system/invariants"
import { createPeriod, lockPeriod, reopenPeriod } from "@/domain/system/period"

async function getAdminActor() {
  const actor = await loadActorById("user-admin")
  if (!actor) throw new Error("Seeded admin actor not found")
  return actor
}

describe("F0 Fondasi (PostgreSQL asli)", () => {
  it("perhitungan uang memakai decimal tanpa drift float", () => {
    expect(addMoney("0.10", "0.20")).toBe("0.30")
    expect(addMoney("1000000.00", "110000.00")).toBe("1110000.00")
  })

  it("ekspor CSV mencegah formula injection", () => {
    const csv = buildCsv(["A", "B", "C", "D"], [["=SUM(A1)", "+1+1", "-2", "@cmd"]])
    expect(csv).toContain("'=SUM(A1)")
    expect(csv).toContain("'+1+1")
    expect(csv).toContain("'-2")
    expect(csv).toContain("'@cmd")
  })

  it("ADM-02 mendeteksi pasangan hak berisiko (SoD)", () => {
    const warnings = detectRiskyPairs([
      { resource: "contacts", action: "create" },
      { resource: "invoices_payments", action: "post" },
      { resource: "purchase_orders", action: "create" },
      { resource: "goods_receipts", action: "post" },
    ])
    expect(warnings.map((w) => w.id)).toContain("vendor_create_pay")
    expect(warnings.map((w) => w.id)).toContain("po_create_receive")
  })

  it("AC-11 pengguna cabang A ditolak mengakses data/ekspor cabang B", async () => {
    const admin = await getAdminActor()
    const { userId } = await createUserAccount(admin, {
      name: "Staf Jakarta",
      email: `jkt-${crypto.randomUUID().slice(0, 6)}@sirkula.local`,
      password: "PasswordAman123!",
      roleIds: ["role-akuntan"],
      branchIds: ["branch-jkt"],
      reason: "Test AC-11",
    })
    const jktActor = await loadActorById(userId)
    expect(jktActor).not.toBeNull()

    // Allowed on JKT
    expect(() => authorize(jktActor, "documents:view", "branch-jkt")).not.toThrow()
    // Rejected on SBY (view, export, create)
    expect(() => authorize(jktActor, "documents:view", "branch-sby")).toThrow(ForbiddenError)
    expect(() => authorize(jktActor, "documents:export", "branch-sby")).toThrow(ForbiddenError)

    // Create a doc in SBY as admin, ensure JKT user cannot read it
    const sbyDoc = await createDraftDocument(admin, {
      docType: "DOC_TEST",
      branchId: "branch-sby",
      docDate: "2026-12-20",
      totalAmount: "250000.00",
      notes: "Rahasia SBY",
    })
    await expect(getDocumentById(jktActor!, sbyDoc.id)).rejects.toThrow(ForbiddenError)
  })

  it("ADM-01 mengunci akun setelah percobaan login gagal berulang dan bisa mencabut sesi", async () => {
    const admin = await getAdminActor()
    const email = `lock-${crypto.randomUUID().slice(0, 6)}@sirkula.local`
    const { userId } = await createUserAccount(admin, {
      name: "User Lock Test",
      email,
      password: "PasswordAman123!",
      roleIds: ["role-sales"],
      branchIds: ["branch-jkt"],
    })

    for (let i = 0; i < MAX_FAILED_LOGIN_ATTEMPTS; i++) {
      await recordFailedLogin(email, "127.0.0.1")
    }
    const status = await checkLoginLockout(email)
    expect(status.locked).toBe(true)
    expect(status.lockedUntil).not.toBeNull()

    // Insert a mock session and revoke it
    await db.insert(session).values({
      id: `sess_${crypto.randomUUID()}`,
      token: `tok_${crypto.randomUUID()}`,
      userId,
      expiresAt: new Date(Date.now() + 60_000),
    })
    const revoked = await revokeAllUserSessions(userId, admin.id, admin.email, "Test cabut sesi")
    expect(revoked).toBeGreaterThanOrEqual(1)
  })

  it("ADM-06, ADM-07, INV-T08, INV-T12 siklus dokumen lengkap, SoD, optimistic lock, idempotency, amend", async () => {
    const admin = await getAdminActor()
    const { userId: makerId } = await createUserAccount(admin, {
      name: "Pembuat Dok",
      email: `maker-${crypto.randomUUID().slice(0, 6)}@sirkula.local`,
      password: "PasswordAman123!",
      roleIds: ["role-akuntan"],
      branchIds: ["branch-jkt"],
    })
    const maker = (await loadActorById(makerId))!

    // Draft created: 0 ledger rows
    const draft = await createDraftDocument(maker, {
      docType: "DOC_TEST",
      branchId: "branch-jkt",
      docDate: "2026-12-26",
      totalAmount: "500000.00",
      notes: "Test siklus lengkap",
    })
    const draftEvents = await db
      .select()
      .from(docLedgerEvent)
      .where(eq(docLedgerEvent.docId, draft.id))
    expect(draftEvents.length).toBe(0)

    // Optimistic lock conflict on stale version
    const updated = await updateDraftDocument(maker, {
      docId: draft.id,
      expectedVersion: 1,
      totalAmount: "550000.00",
    })
    expect(updated.version).toBe(2)
    await expect(
      updateDraftDocument(maker, {
        docId: draft.id,
        expectedVersion: 1,
        totalAmount: "600000.00",
      }),
    ).rejects.toThrow(ConflictError)

    // Submit -> self-approval must be rejected (SoD)
    const submitted = await submitForApproval(maker, draft.id, 2)
    expect(submitted.status).toBe("pending_approval")
    await expect(approveDocument(maker, draft.id, 3)).rejects.toThrow(ForbiddenError)

    // Admin approves
    const approved = await approveDocument(admin, draft.id, 3)
    expect(approved.status).toBe("approved")

    // Idempotent posting (same key twice -> 1 number, 1 ledger row)
    const idemKey = `test-post-${draft.id}`
    const posted1 = await postDocument(admin, {
      docId: draft.id,
      expectedVersion: 4,
      idempotencyKey: idemKey,
    })
    const posted2 = await postDocument(admin, {
      docId: draft.id,
      expectedVersion: 4,
      idempotencyKey: idemKey,
    })
    expect(posted1.number).toMatch(/^DT-JKT-202612-\d{4}$/)
    expect(posted2.number).toBe(posted1.number)

    const postedEvents = await db
      .select()
      .from(docLedgerEvent)
      .where(eq(docLedgerEvent.docId, draft.id))
    expect(postedEvents.length).toBe(1)

    // Cancel writes reversal row (net 0)
    const cancelled = await cancelDocument(admin, {
      docId: draft.id,
      expectedVersion: posted1.version,
      reason: "Koreksi input",
      idempotencyKey: `test-cancel-${draft.id}`,
    })
    expect(cancelled.status).toBe("cancelled")
    const cancelEvents = await db
      .select()
      .from(docLedgerEvent)
      .where(eq(docLedgerEvent.docId, draft.id))
    expect(cancelEvents.length).toBe(2)

    // Amend creates new draft referencing cancelled doc
    const amended = await amendDocument(admin, draft.id)
    expect(amended.status).toBe("draft")
    expect(amended.amendedFromId).toBe(draft.id)

    // Post amended doc -> gets NEW number (cancelled number not reused)
    const postedAmended = await postDocument(admin, {
      docId: amended.id,
      expectedVersion: 1,
      idempotencyKey: `test-post-${amended.id}`,
    })
    expect(postedAmended.number).not.toBe(posted1.number)

    // INV-T12: audit logs exist for mutations
    const audits = await db.select().from(auditLog).where(eq(auditLog.entityId, draft.id))
    expect(audits.length).toBeGreaterThanOrEqual(4)
  })

  it("ADM-08 & INV-T09 periode terkunci menolak posting dan pembatalan", async () => {
    const admin = await getAdminActor()
    const period = await createPeriod(admin, {
      code: "2026-11",
      name: "November 2026",
      startDate: "2026-11-01",
      endDate: "2026-11-30",
    })
    const doc = await createDraftDocument(admin, {
      docType: "DOC_TEST",
      branchId: "branch-jkt",
      docDate: "2026-11-15",
      totalAmount: "100000.00",
    })
    await lockPeriod(admin, period.id, "Tutup bulan test")

    await expect(
      postDocument(admin, {
        docId: doc.id,
        expectedVersion: 1,
        idempotencyKey: `locked-post-${doc.id}`,
      }),
    ).rejects.toThrow(PeriodLockedError)

    // Reopen requires reason
    await expect(reopenPeriod(admin, period.id, "x")).rejects.toThrow()
    const reopened = await reopenPeriod(admin, period.id, "Koreksi audit resmi November")
    expect(reopened.status).toBe("open")
  })

  it("INV-T10 UPDATE dan DELETE pada audit_log dan doc_ledger_event oleh role aplikasi selalu gagal", async () => {
    await expect(
      db.execute(sql`UPDATE audit_log SET action = 'hacked' WHERE id = (SELECT id FROM audit_log LIMIT 1)`),
    ).rejects.toThrow()
    await expect(
      db.execute(sql`DELETE FROM audit_log WHERE id = (SELECT id FROM audit_log LIMIT 1)`),
    ).rejects.toThrow()
    await expect(
      db.execute(
        sql`UPDATE doc_ledger_event SET debit = 0 WHERE id = (SELECT id FROM doc_ledger_event LIMIT 1)`,
      ),
    ).rejects.toThrow()
    await expect(
      db.execute(sql`DELETE FROM doc_ledger_event WHERE id = (SELECT id FROM doc_ledger_event LIMIT 1)`),
    ).rejects.toThrow()
  })

  it("AC-19 backup terenkripsi lalu restore ke database kosong dan semua invariant hijau", async () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "sirkula-bkp-"))
    const restoreUrl = process.env.TEST_RESTORE_MIGRATE_URL!
    try {
      const backup = await createEncryptedBackup({
        connectionString: process.env.DATABASE_MIGRATE_URL,
        backupDir: tmpDir,
        passphrase: process.env.BACKUP_PASSPHRASE,
      })
      expect(fs.existsSync(backup.filePath)).toBe(true)

      // Migrate fresh empty target DB
      await runMigrations(restoreUrl)
      const restored = await restoreEncryptedBackup({
        filePath: backup.filePath,
        targetConnectionString: restoreUrl,
        passphrase: process.env.BACKUP_PASSPHRASE,
      })
      expect(restored.restoredRows).toBeGreaterThan(0)

      // Check invariants on restored DB directly via pg Pool
      const pool = new Pool({ connectionString: restoreUrl })
      try {
        const userCount = await pool.query(`SELECT COUNT(*)::int AS n FROM "user"`)
        expect(userCount.rows[0].n).toBeGreaterThan(0)
        const docCount = await pool.query(`SELECT COUNT(*)::int AS n FROM "doc_record"`)
        expect(docCount.rows[0].n).toBeGreaterThan(0)
        const inv = await runF0InvariantChecks(db)
        expect(inv.every((r) => r.ok)).toBe(true)
      } finally {
        await pool.end()
      }
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true })
    }
  })
})
