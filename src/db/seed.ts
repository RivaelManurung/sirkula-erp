import "dotenv/config"
import { drizzle } from "drizzle-orm/node-postgres"
import { Pool } from "pg"
import { eq } from "drizzle-orm"
import crypto from "node:crypto"
import { scryptSync } from "node:crypto"
import * as schema from "./schema"
import { DEFAULT_ROLES, expandPermissionCodes } from "../domain/auth/constants"

function hashPasswordBetterAuth(password: string): string {
  const salt = crypto.randomBytes(16).toString("hex")
  const key = scryptSync(password.normalize("NFKC"), salt, 64, {
    N: 16384,
    r: 16,
    p: 1,
    maxmem: 128 * 16384 * 16 * 2,
  })
  return `${salt}:${key.toString("hex")}`
}

export async function runSeed(connectionString?: string): Promise<void> {
  const url =
    connectionString ??
    process.env.DATABASE_MIGRATE_URL ??
    process.env.DATABASE_URL ??
    "postgres://postgres:postgres@127.0.0.1:54329/sirkula"

  const pool = new Pool({ connectionString: url })
  const db = drizzle(pool, { schema })

  try {
    // 1. Company profile (ADM-05)
    await db
      .insert(schema.company)
      .values({
        id: "default",
        name: "PT Sirkula Distribusi",
        legalName: "PT Sirkula Distribusi Nusantara",
        npwp: "00.000.000.0-000.000",
        isPkp: true,
        taxRegime: "umum",
        address: "Jl. Contoh No. 1, Jakarta (data contoh)",
        phone: "021-0000000",
        email: "ops@sirkula.local",
        baseCurrency: "IDR",
        fiscalYearStartMonth: 1,
      })
      .onConflictDoNothing()

    // 2. Default branches (MD-01)
    const branches = [
      {
        id: "branch-jkt",
        code: "JKT",
        name: "Jakarta",
        address: "Kawasan Industri Pulogadung, Jakarta Timur (contoh)",
        phone: "021-0000001",
        nitku: "0000000000000000000001",
        docSeries: "JKT",
        active: true,
      },
      {
        id: "branch-sby",
        code: "SBY",
        name: "Surabaya",
        address: "Kawasan Industri Rungkut, Surabaya (contoh)",
        phone: "031-0000002",
        nitku: "0000000000000000000002",
        docSeries: "SBY",
        active: true,
      },
    ]
    for (const b of branches) {
      await db.insert(schema.branch).values(b).onConflictDoNothing()
    }

    // 3. Roles & default permissions (ADM-02)
    for (const roleDef of DEFAULT_ROLES) {
      const roleId = `role-${roleDef.code}`
      await db
        .insert(schema.role)
        .values({
          id: roleId,
          code: roleDef.code,
          name: roleDef.name,
          description: roleDef.description,
          isSystem: true,
        })
        .onConflictDoNothing()

      for (const [resource, codes] of Object.entries(roleDef.permissions)) {
        if (!codes) continue
        for (const action of expandPermissionCodes(codes)) {
          await db
            .insert(schema.rolePermission)
            .values({
              id: `rp-${roleDef.code}-${resource}-${action}`,
              roleId,
              resource,
              action,
            })
            .onConflictDoNothing()
        }
      }
    }

    // 4. Initial admin user (ADM-01)
    const adminEmail = (process.env.SEED_ADMIN_EMAIL ?? "admin@sirkula.local").toLowerCase()
    const envAdminPassword = process.env.SEED_ADMIN_PASSWORD?.trim()
    if (!envAdminPassword && process.env.NODE_ENV === "production") {
      throw new Error("SEED_ADMIN_PASSWORD wajib diisi saat seed di lingkungan produksi.")
    }
    const adminPassword = envAdminPassword || crypto.randomBytes(16).toString("base64url")
    const adminName = process.env.SEED_ADMIN_NAME ?? "Admin Sirkula"

    const existingAdmin = await db
      .select()
      .from(schema.user)
      .where(eq(schema.user.email, adminEmail))

    const adminId = existingAdmin[0]?.id ?? "user-admin"
    if (existingAdmin.length === 0) {
      await db.insert(schema.user).values({
        id: adminId,
        name: adminName,
        email: adminEmail,
        emailVerified: true,
        active: true,
      })
      await db.insert(schema.authAccount).values({
        id: `acc-${adminId}`,
        accountId: adminId,
        providerId: "credential",
        userId: adminId,
        password: hashPasswordBetterAuth(adminPassword),
      })
    }

    for (const rId of ["role-admin_sistem", "role-pemilik", "role-akuntan"]) {
      await db
        .insert(schema.userRole)
        .values({ userId: adminId, roleId: rId, assignedBy: "seed" })
        .onConflictDoNothing()
    }
    for (const b of branches) {
      await db
        .insert(schema.userBranch)
        .values({ userId: adminId, branchId: b.id, assignedBy: "seed" })
        .onConflictDoNothing()
    }

    // 5. Accounting periods (ADM-08)
    const periods = [
      {
        id: "period-2026-12",
        code: "2026-12",
        name: "Desember 2026",
        startDate: "2026-12-01",
        endDate: "2026-12-31",
        status: "open",
      },
      {
        id: "period-2027-01",
        code: "2027-01",
        name: "Januari 2027",
        startDate: "2027-01-01",
        endDate: "2027-01-31",
        status: "open",
      },
    ]
    for (const p of periods) {
      await db.insert(schema.accountingPeriod).values(p).onConflictDoNothing()
    }

    // 6. Document numbering counters (ADM-06)
    const docTypes = [
      { docType: "DOC_TEST", prefix: "DT" },
      { docType: "SALES_ORDER", prefix: "SO" },
      { docType: "PURCHASE_ORDER", prefix: "PO" },
      { docType: "JOURNAL", prefix: "JU" },
    ]
    for (const b of branches) {
      for (const dt of docTypes) {
        await db
          .insert(schema.docCounter)
          .values({
            id: `ctr-${dt.docType}-${b.code}-202612`,
            docType: dt.docType,
            branchId: b.id,
            period: "202612",
            prefix: dt.prefix,
            nextSeq: 1,
            padding: 4,
            format: "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}",
          })
          .onConflictDoNothing()
      }
    }

    // 7. Unverified Lampiran A configurations (effective-dated, marked belum diverifikasi)
    const configs = [
      {
        id: "cfg-ppn-2025",
        category: "tax",
        key: "ppn_non_mewah",
        label: "PPN Non-Mewah (DPP Nilai Lain)",
        value: { ratePercent: "12", dppNumerator: "11", dppDenominator: "12" },
        effectiveFrom: "2025-01-01",
        legalBasis: "PMK 131/2024 (V-04, V-05 belum diverifikasi)",
        verified: false,
        note: "Belum diverifikasi dari pasal asli dan perubahan 1 Jan 2027.",
      },
      {
        id: "cfg-pph23-jasa",
        category: "tax",
        key: "pph23_jasa_sewa",
        label: "PPh 23 Jasa & Sewa Non-Tanah/Bangunan",
        value: { ratePercent: "2" },
        effectiveFrom: "2025-01-01",
        legalBasis: "UU PPh / V-04 (belum diverifikasi)",
        verified: false,
        note: "Belum diverifikasi.",
      },
      {
        id: "cfg-pdp-pp33",
        category: "compliance",
        key: "uu_pdp_pp33_2026",
        label: "Kepatuhan UU PDP / PP 33/2026",
        value: { breachNoticeHours: 72 },
        effectiveFrom: "2027-01-16",
        legalBasis: "PP 33/2026 (V-16 belum diverifikasi)",
        verified: false,
        note: "Tanggal berlaku dan teks pasal belum diverifikasi langsung.",
      },
      {
        id: "cfg-retensi-10th",
        category: "compliance",
        key: "retensi_dokumen_tahun",
        label: "Retensi Dokumen Pembukuan (tahun)",
        value: { years: 10 },
        effectiveFrom: "2025-01-01",
        legalBasis: "UU KUP Ps. 28(11) / UU 8/1997 Ps. 11 (V-17 belum diverifikasi)",
        verified: false,
        note: "Frasa dokumen elektronik belum diverifikasi dari sumber asli.",
      },
    ]
    for (const c of configs) {
      await db.insert(schema.appConfig).values(c).onConflictDoNothing()
    }

    console.log("[seed] F0 seed completed (idempotent)")
  } finally {
    await pool.end()
  }
}

if (require.main === module) {
  runSeed().catch((err) => {
    console.error("[seed] failed:", err)
    process.exit(1)
  })
}
