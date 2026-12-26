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
      { docType: "OPENING_BALANCE", prefix: "SAJ" },
      { docType: "OPENING_STOCK", prefix: "SAS" },
      { docType: "STOCK_ADJUSTMENT", prefix: "ADJ" },
      { docType: "STOCK_COUNT", prefix: "OPN" },
      { docType: "STOCK_TRANSFER", prefix: "TRF" },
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

    // 8. F1 Warehouses (MD-02)
    const warehouses = [
      { id: "wh-jkt-main", code: "JKT-UTAMA", name: "Gudang Utama Jakarta", branchId: "branch-jkt", type: "biasa" },
      { id: "wh-jkt-transit", code: "JKT-TRANSIT", name: "Gudang Transit Jakarta", branchId: "branch-jkt", type: "transit" },
      { id: "wh-jkt-quar", code: "JKT-KARANTINA", name: "Gudang Karantina Jakarta", branchId: "branch-jkt", type: "karantina" },
      { id: "wh-sby-main", code: "SBY-UTAMA", name: "Gudang Utama Surabaya", branchId: "branch-sby", type: "biasa" },
      { id: "wh-sby-transit", code: "SBY-TRANSIT", name: "Gudang Transit Surabaya", branchId: "branch-sby", type: "transit" },
      { id: "wh-sby-quar", code: "SBY-KARANTINA", name: "Gudang Karantina Surabaya", branchId: "branch-sby", type: "karantina" },
    ]
    for (const w of warehouses) {
      await db.insert(schema.warehouse).values(w).onConflictDoNothing()
    }
    await db
      .update(schema.branch)
      .set({ defaultWarehouseId: "wh-jkt-main" })
      .where(eq(schema.branch.id, "branch-jkt"))
    await db
      .update(schema.branch)
      .set({ defaultWarehouseId: "wh-sby-main" })
      .where(eq(schema.branch.id, "branch-sby"))

    // 9. F1 UOMs (MD-04)
    const uoms = [
      { id: "uom-pcs", code: "PCS", name: "Pcs" },
      { id: "uom-dus", code: "DUS", name: "Dus" },
      { id: "uom-sak", code: "SAK", name: "Sak" },
      { id: "uom-box", code: "BOX", name: "Box" },
      { id: "uom-unit", code: "UNIT", name: "Unit" },
      { id: "uom-kg", code: "KG", name: "Kilogram" },
      { id: "uom-ltr", code: "LTR", name: "Liter" },
    ]
    for (const u of uoms) {
      await db.insert(schema.uom).values(u).onConflictDoNothing()
    }

    // 10. F1 Payment Terms (MD-07)
    const paymentTerms = [
      { id: "term-cod", code: "COD", name: "Tunai / COD", days: 0, installmentsJson: [] },
      { id: "term-net14", code: "NET14", name: "14 Hari", days: 14, installmentsJson: [] },
      { id: "term-net30", code: "NET30", name: "30 Hari", days: 30, installmentsJson: [] },
      { id: "term-net45", code: "NET45", name: "45 Hari", days: 45, installmentsJson: [] },
    ]
    for (const pt of paymentTerms) {
      await db.insert(schema.paymentTerm).values(pt).onConflictDoNothing()
    }

    // 11. F1 COA Indonesia template (MD-08, verified=false: wajib divalidasi akuntan / V-01)
    const accounts = [
      { id: "acc-1000", code: "1000", name: "Aset", type: "asset", parentId: null, isGroup: true, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-1100", code: "1100", name: "Kas & Bank", type: "asset", parentId: "acc-1000", isGroup: true, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-1110", code: "1110", name: "Kas Kecil", type: "asset", parentId: "acc-1100", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-1120", code: "1120", name: "Bank Operasional", type: "asset", parentId: "acc-1100", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-1200", code: "1200", name: "Piutang", type: "asset", parentId: "acc-1000", isGroup: true, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-1210", code: "1210", name: "Piutang Usaha", type: "asset", parentId: "acc-1200", isGroup: false, isControl: true, controlType: "receivable", normalBalance: "debit" },
      { id: "acc-1300", code: "1300", name: "Persediaan", type: "asset", parentId: "acc-1000", isGroup: true, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-1310", code: "1310", name: "Persediaan Barang Dagang", type: "asset", parentId: "acc-1300", isGroup: false, isControl: true, controlType: "inventory", normalBalance: "debit" },
      { id: "acc-1320", code: "1320", name: "Persediaan Dalam Perjalanan", type: "asset", parentId: "acc-1300", isGroup: false, isControl: true, controlType: "inventory", normalBalance: "debit" },
      { id: "acc-1400", code: "1400", name: "Pajak Dibayar Dimuka", type: "asset", parentId: "acc-1000", isGroup: true, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-1410", code: "1410", name: "PPN Masukan", type: "asset", parentId: "acc-1400", isGroup: false, isControl: true, controlType: "tax", normalBalance: "debit" },

      { id: "acc-2000", code: "2000", name: "Kewajiban", type: "liability", parentId: null, isGroup: true, isControl: false, controlType: null, normalBalance: "credit" },
      { id: "acc-2110", code: "2110", name: "Utang Usaha", type: "liability", parentId: "acc-2000", isGroup: false, isControl: true, controlType: "payable", normalBalance: "credit" },
      { id: "acc-2150", code: "2150", name: "GRNI (Barang Diterima Belum Ditagih)", type: "liability", parentId: "acc-2000", isGroup: false, isControl: true, controlType: "grni", normalBalance: "credit" },
      { id: "acc-2200", code: "2200", name: "Utang Pajak", type: "liability", parentId: "acc-2000", isGroup: true, isControl: false, controlType: null, normalBalance: "credit" },
      { id: "acc-2210", code: "2210", name: "PPN Keluaran", type: "liability", parentId: "acc-2200", isGroup: false, isControl: true, controlType: "tax", normalBalance: "credit" },
      { id: "acc-2220", code: "2220", name: "Utang PPh 23", type: "liability", parentId: "acc-2200", isGroup: false, isControl: true, controlType: "tax", normalBalance: "credit" },

      { id: "acc-3000", code: "3000", name: "Ekuitas", type: "equity", parentId: null, isGroup: true, isControl: false, controlType: null, normalBalance: "credit" },
      { id: "acc-3100", code: "3100", name: "Modal Disetor", type: "equity", parentId: "acc-3000", isGroup: false, isControl: false, controlType: null, normalBalance: "credit" },
      { id: "acc-3200", code: "3200", name: "Laba Ditahan", type: "equity", parentId: "acc-3000", isGroup: false, isControl: false, controlType: null, normalBalance: "credit" },
      { id: "acc-3900", code: "3900", name: "Ekuitas Saldo Awal", type: "equity", parentId: "acc-3000", isGroup: false, isControl: false, controlType: null, normalBalance: "credit" },

      { id: "acc-4000", code: "4000", name: "Pendapatan", type: "revenue", parentId: null, isGroup: true, isControl: false, controlType: null, normalBalance: "credit" },
      { id: "acc-4100", code: "4100", name: "Penjualan Barang Dagang", type: "revenue", parentId: "acc-4000", isGroup: false, isControl: false, controlType: null, normalBalance: "credit" },
      { id: "acc-4200", code: "4200", name: "Retur Penjualan", type: "revenue", parentId: "acc-4000", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },

      { id: "acc-5000", code: "5000", name: "Harga Pokok & Beban", type: "expense", parentId: null, isGroup: true, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-5100", code: "5100", name: "HPP Barang Dagang", type: "expense", parentId: "acc-5000", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-5200", code: "5200", name: "Selisih Persediaan", type: "expense", parentId: "acc-5000", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-5250", code: "5250", name: "Selisih Harga Beli", type: "expense", parentId: "acc-5000", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-5300", code: "5300", name: "Beban Operasional Umum", type: "expense", parentId: "acc-5000", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },
      { id: "acc-5900", code: "5900", name: "Selisih Pembulatan", type: "expense", parentId: "acc-5000", isGroup: false, isControl: false, controlType: null, normalBalance: "debit" },
    ]
    for (const acc of accounts) {
      await db.insert(schema.account).values({ ...acc, active: true, verified: false }).onConflictDoNothing()
    }

    // 12. F1 Account Mappings (MD-09, verified=false: V-01 belum diverifikasi akuntan)
    const mappings = [
      { id: "map-inv", key: "inventory_default", label: "Persediaan Default", accountId: "acc-1310", description: "Akun persediaan barang dagang" },
      { id: "map-transit", key: "inventory_transit", label: "Persediaan Dalam Perjalanan", accountId: "acc-1320", description: "Akun transit transfer antar gudang" },
      { id: "map-var", key: "inventory_variance", label: "Selisih Persediaan", accountId: "acc-5200", description: "Selisih opname dan penyesuaian stok" },
      { id: "map-opening", key: "opening_equity", label: "Ekuitas Saldo Awal", accountId: "acc-3900", description: "Lawan saldo awal stok/piutang/utang" },
      { id: "map-ar", key: "receivable_default", label: "Piutang Usaha Default", accountId: "acc-1210", description: "Akun kontrol piutang usaha" },
      { id: "map-ap", key: "payable_default", label: "Utang Usaha Default", accountId: "acc-2110", description: "Akun kontrol utang usaha" },
      { id: "map-grni", key: "grni_default", label: "GRNI Default", accountId: "acc-2150", description: "Barang diterima belum ditagih" },
      { id: "map-sales", key: "sales_default", label: "Penjualan Default", accountId: "acc-4100", description: "Pendapatan penjualan barang dagang" },
      { id: "map-cogs", key: "cogs_default", label: "HPP Default", accountId: "acc-5100", description: "Harga pokok penjualan" },
      { id: "map-ppn-out", key: "ppn_output", label: "PPN Keluaran", accountId: "acc-2210", description: "Utang PPN keluaran" },
      { id: "map-ppn-in", key: "ppn_input", label: "PPN Masukan", accountId: "acc-1410", description: "Aset PPN masukan" },
      { id: "map-pph23", key: "pph23_payable", label: "Utang PPh 23", accountId: "acc-2220", description: "Potongan PPh 23 dipungut" },
      { id: "map-round", key: "rounding_diff", label: "Selisih Pembulatan", accountId: "acc-5900", description: "Selisih pembulatan pajak/jurnal" },
    ]
    for (const m of mappings) {
      await db.insert(schema.accountMapping).values({ ...m, verified: false }).onConflictDoNothing()
    }

    // 13. F1 Tax Codes & Effective-Dated Rates (MD-10, TAX-01, verified=false: V-04/V-05)
    const taxCodes = [
      { id: "tax-ppn", code: "PPN", name: "PPN Non-Mewah (DPP Nilai Lain)", taxType: "ppn", outputAccountId: "acc-2210", inputAccountId: "acc-1410" },
      { id: "tax-ppn-mewah", code: "PPN_MEWAH", name: "PPN Barang Mewah", taxType: "ppn", outputAccountId: "acc-2210", inputAccountId: "acc-1410" },
      { id: "tax-pph23", code: "PPH23_JASA", name: "PPh 23 Jasa/Sewa", taxType: "pph", outputAccountId: "acc-2220", inputAccountId: null },
      { id: "tax-non", code: "BEBAS", name: "Non-Pajak / Bebas PPN", taxType: "ppn", outputAccountId: null, inputAccountId: null },
    ]
    for (const tc of taxCodes) {
      await db.insert(schema.taxCode).values(tc).onConflictDoNothing()
    }
    const taxRates = [
      {
        id: "tr-ppn-2025",
        taxCodeId: "tax-ppn",
        ratePercent: "12.0000",
        dppNumerator: "11.0000",
        dppDenominator: "12.0000",
        effectiveFrom: "2025-01-01",
        legalBasis: "PMK 131/2024 (V-04, V-05 belum diverifikasi)",
        verified: false,
        note: "Belum diverifikasi dari pasal asli dan aturan pembulatan DJP/Coretax.",
      },
      {
        id: "tr-ppn-mewah-2025",
        taxCodeId: "tax-ppn-mewah",
        ratePercent: "12.0000",
        dppNumerator: "1.0000",
        dppDenominator: "1.0000",
        effectiveFrom: "2025-01-01",
        legalBasis: "PMK 131/2024 (V-04 belum diverifikasi)",
        verified: false,
        note: "Belum diverifikasi.",
      },
      {
        id: "tr-pph23-2025",
        taxCodeId: "tax-pph23",
        ratePercent: "2.0000",
        dppNumerator: "1.0000",
        dppDenominator: "1.0000",
        effectiveFrom: "2025-01-01",
        legalBasis: "UU PPh / V-04 (belum diverifikasi)",
        verified: false,
        note: "Belum diverifikasi.",
      },
      {
        id: "tr-non-2025",
        taxCodeId: "tax-non",
        ratePercent: "0.0000",
        dppNumerator: "1.0000",
        dppDenominator: "1.0000",
        effectiveFrom: "2025-01-01",
        legalBasis: "Non-pajak",
        verified: true,
        note: null,
      },
    ]
    for (const tr of taxRates) {
      await db.insert(schema.taxRate).values(tr).onConflictDoNothing()
    }

    // 14. F1 Item Categories & Dimensions (MD-03, MD-11)
    await db
      .insert(schema.itemCategory)
      .values({
        id: "cat-umum",
        code: "UMUM",
        name: "Barang Dagang Umum",
        inventoryAccountId: "acc-1310",
        cogsAccountId: "acc-5100",
        salesAccountId: "acc-4100",
      })
      .onConflictDoNothing()

    const dimensions = [
      { id: "dim-dept-ops", type: "department", code: "OPS", name: "Operasional" },
      { id: "dim-dept-sls", type: "department", code: "SLS", name: "Penjualan" },
      { id: "dim-dept-fin", type: "department", code: "FIN", name: "Keuangan" },
      { id: "dim-prj-umum", type: "project", code: "UMUM", name: "Operasional Umum" },
    ]
    for (const d of dimensions) {
      await db.insert(schema.dimension).values(d).onConflictDoNothing()
    }

    console.log("[seed] F0+F1 seed completed (idempotent)")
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
