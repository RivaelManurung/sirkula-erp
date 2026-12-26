import { beforeAll, describe, expect, it } from "vitest"
import { eq, sql } from "drizzle-orm"
import { db } from "@/db"
import { stockBalance, stockLedger, user, userBranch, userRole } from "@/db/schema"
import { loadActorById, type Actor } from "@/domain/auth/authorize"
import { runAllInvariantChecks } from "@/domain/system/invariants"
import { calculateTaxSnapshot } from "@/domain/tax/tax-engine"
import {
  createItem,
  createWarehouse,
  createParty,
  addItemUomConversion,
} from "@/domain/master/service"
import {
  createJournalDraft,
  postJournalDraft,
  reverseJournalEntry,
  getTrialBalance,
} from "@/domain/accounting/service"
import {
  createStockDocument,
  postStockDocument,
  createStockTransfer,
  dispatchStockTransfer,
  receiveStockTransfer,
  getStockCard,
  getStockBalanceReport,
  getBatchFefoCandidates,
} from "@/domain/inventory/service"
import {
  previewOpeningStockImport,
  commitImportBatch,
} from "@/domain/system/import-service"
import { buildCsv } from "@/domain/shared/csv"
import { buildExcelBuffer } from "@/domain/shared/excel"

describe("Sirkula ERP — Fase F1 Inti (PostgreSQL Asli)", () => {
  let admin: Actor
  let gudang: Actor
  let whA: { id: string }
  let whB: { id: string }
  let whTransit: { id: string }

  beforeAll(async () => {
    const loaded = await loadActorById("user-admin")
    if (!loaded) throw new Error("Admin seed tidak ditemukan")
    admin = loaded

    // Buat aktor Gudang untuk mematuhi pemisahan tugas PRD bagian 2
    await db
      .insert(user)
      .values({
        id: "user-gudang-f1",
        name: "Staf Gudang F1",
        email: "gudang-f1@sirkula.local",
        emailVerified: true,
        active: true,
      })
      .onConflictDoNothing()
    await db
      .insert(userRole)
      .values({ userId: "user-gudang-f1", roleId: "role-gudang", assignedBy: "test" })
      .onConflictDoNothing()
    await db
      .insert(userBranch)
      .values({ userId: "user-gudang-f1", branchId: "branch-jkt", assignedBy: "test" })
      .onConflictDoNothing()

    const loadedGudang = await loadActorById("user-gudang-f1")
    if (!loadedGudang) throw new Error("Gudang test user tidak ditemukan")
    gudang = loadedGudang

    whA = await createWarehouse(gudang, {
      code: "TEST-GDA",
      name: "Gudang Test A",
      branchId: "branch-jkt",
      type: "biasa",
    })
    whB = await createWarehouse(gudang, {
      code: "TEST-GDB",
      name: "Gudang Test B",
      branchId: "branch-jkt",
      type: "biasa",
    })
    whTransit = { id: "wh-jkt-transit" }
  })

  it("TAX-01: menghitung PPN 12% dengan faktor DPP 11/12 dari DB (tanpa float)", async () => {
    const snap = await calculateTaxSnapshot("tax-ppn", "1000000.00", "2026-12-26")
    expect(snap.dppAmount).toBe("916666.67")
    expect(snap.taxAmount).toBe("110000.00")
    expect(snap.totalAmount).toBe("1110000.00")
    expect(snap.verified).toBe(false)
  })

  it("AC-01: terima 1 dus (= 12 pcs), keluar 3 pcs -> sisa 9 pcs & satuan dasar terkunci", async () => {
    const item = await createItem(admin, {
      sku: "SKU-AC01",
      name: "Barang AC01",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "none",
      categoryId: "cat-umum",
    })
    await addItemUomConversion(admin, {
      itemId: item.id,
      uomId: "uom-dus",
      conversionFactor: "12.000000000",
    })

    const opening = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-01",
      postingDate: "2026-12-01",
      reason: "Saldo awal AC-01",
      lines: [
        {
          itemId: item.id,
          uomId: "uom-dus",
          qty: "1.000000",
          unitCost: "10000.000000",
        },
      ],
    })
    await postStockDocument(gudang, opening.id)

    const adj = await createStockDocument(gudang, {
      docType: "STOCK_ADJUSTMENT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-02",
      postingDate: "2026-12-02",
      reason: "Keluar 3 pcs AC-01",
      lines: [
        {
          itemId: item.id,
          uomId: "uom-pcs",
          qty: "-3.000000",
          unitCost: "0.000000",
        },
      ],
    })
    await postStockDocument(gudang, adj.id)

    const [bal] = await db
      .select()
      .from(stockBalance)
      .where(sql`item_id = ${item.id} AND warehouse_id = ${whA.id}`)
    expect(bal.qty).toBe("9.000000")
    expect(bal.value).toBe("90000.00")

    // Pastikan kartu stok tercatat (INV-07)
    const card = await getStockCard(gudang, { itemId: item.id, warehouseId: whA.id })
    expect(card.length).toBe(2)
  })

  it("AC-02: rata-rata bergerak 8@10 + 4@16 -> keluar 10 bernilai 120, sisa 2 bernilai 24", async () => {
    const item = await createItem(admin, {
      sku: "SKU-AC02",
      name: "Barang AC02",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "none",
      categoryId: "cat-umum",
    })

    const doc1 = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-01",
      postingDate: "2026-12-01",
      reason: "Batch 1",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "8.000000", unitCost: "10.000000" }],
    })
    await postStockDocument(gudang, doc1.id)

    const doc2 = await createStockDocument(gudang, {
      docType: "STOCK_ADJUSTMENT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-02",
      postingDate: "2026-12-02",
      reason: "Masuk 4 @16",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "4.000000", unitCost: "16.000000" }],
    })
    await postStockDocument(gudang, doc2.id)

    const doc3 = await createStockDocument(gudang, {
      docType: "STOCK_ADJUSTMENT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-03",
      postingDate: "2026-12-03",
      reason: "Keluar 10",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "-10.000000", unitCost: "0.000000" }],
    })
    await postStockDocument(gudang, doc3.id)

    const [bal] = await db
      .select()
      .from(stockBalance)
      .where(sql`item_id = ${item.id} AND warehouse_id = ${whA.id}`)
    expect(bal.qty).toBe("2.000000")
    expect(bal.value).toBe("24.00")

    const ledgers = await db
      .select()
      .from(stockLedger)
      .where(sql`item_id = ${item.id} AND doc_id = ${doc3.id}`)
    expect(ledgers[0].unitCost).toBe("12.000000")
    expect(ledgers[0].valueDelta).toBe("-120.00")
  })

  it("BR-01 & BR-02: tolak stok negatif dan tolak backdate stok sebelum gerakan terakhir", async () => {
    const item = await createItem(admin, {
      sku: "SKU-BR01",
      name: "Barang BR01",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "none",
      categoryId: "cat-umum",
    })
    const doc1 = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-10",
      postingDate: "2026-12-10",
      reason: "Awal BR",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "5.000000", unitCost: "100.000000" }],
    })
    await postStockDocument(gudang, doc1.id)

    // BR-01: keluar 6 > 5
    const negDoc = await createStockDocument(gudang, {
      docType: "STOCK_ADJUSTMENT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-11",
      postingDate: "2026-12-11",
      reason: "Negatif test",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "-6.000000", unitCost: "0.000000" }],
    })
    await expect(postStockDocument(gudang, negDoc.id)).rejects.toThrow(/tidak cukup/i)

    // BR-02: backdate 2026-12-05 < 2026-12-10
    const backDoc = await createStockDocument(gudang, {
      docType: "STOCK_ADJUSTMENT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-05",
      postingDate: "2026-12-05",
      reason: "Backdate test",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "1.000000", unitCost: "100.000000" }],
    })
    await expect(postStockDocument(gudang, backDoc.id)).rejects.toThrow(/mundur|terakhir/i)
  })

  it("AC-03: transfer 20 dari A ke B, B menerima 18 -> A -20, B +18, 2 dalam perjalanan", async () => {
    const item = await createItem(admin, {
      sku: "SKU-AC03",
      name: "Barang AC03",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "none",
      categoryId: "cat-umum",
    })
    const open = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-01",
      postingDate: "2026-12-01",
      reason: "Awal AC-03",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "20.000000", unitCost: "5000.000000" }],
    })
    await postStockDocument(gudang, open.id)

    const trf = await createStockTransfer(gudang, {
      branchId: "branch-jkt",
      fromWarehouseId: whA.id,
      transitWarehouseId: whTransit.id,
      toWarehouseId: whB.id,
      docDate: "2026-12-05",
      notes: "Transfer AC-03",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "20.000000" }],
    })
    await dispatchStockTransfer(gudang, trf.id, "2026-12-05")
    const received = await receiveStockTransfer(gudang, {
      transferId: trf.id,
      receiveDate: "2026-12-06",
      lines: [{ lineId: trf.lines[0].id, receivedQty: "18.000000" }],
    })

    expect(received.status).toBe("partially_received")

    const [balA] = await db
      .select()
      .from(stockBalance)
      .where(sql`item_id = ${item.id} AND warehouse_id = ${whA.id}`)
    const [balB] = await db
      .select()
      .from(stockBalance)
      .where(sql`item_id = ${item.id} AND warehouse_id = ${whB.id}`)
    const [balT] = await db
      .select()
      .from(stockBalance)
      .where(sql`item_id = ${item.id} AND warehouse_id = ${whTransit.id}`)

    expect(balA.qty).toBe("0.000000")
    expect(balA.value).toBe("0.00")
    expect(balB.qty).toBe("18.000000")
    expect(balT.qty).toBe("2.000000")
  })

  it("AC-04: stok sistem 20, fisik 18, posting opname -> penyesuaian -2 & jurnal selisih persediaan", async () => {
    const item = await createItem(admin, {
      sku: "SKU-AC04",
      name: "Barang AC04",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "none",
      categoryId: "cat-umum",
    })
    const open = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-01",
      postingDate: "2026-12-01",
      reason: "Awal AC-04",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "20.000000", unitCost: "10000.000000" }],
    })
    await postStockDocument(gudang, open.id)

    const opname = await createStockDocument(gudang, {
      docType: "STOCK_COUNT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-15",
      postingDate: "2026-12-15",
      reason: "Opname bulanan AC-04",
      blindCount: true,
      lines: [
        {
          itemId: item.id,
          uomId: "uom-pcs",
          countedQty: "18.000000",
          unitCost: "0.000000",
        },
      ],
    })
    const posted = await postStockDocument(gudang, opname.id)
    expect(posted.status).toBe("posted")
    expect(posted.journalEntryId).toBeTruthy()

    const [bal] = await db
      .select()
      .from(stockBalance)
      .where(sql`item_id = ${item.id} AND warehouse_id = ${whA.id}`)
    expect(bal.qty).toBe("18.000000")
    expect(bal.value).toBe("180000.00")
  })

  it("INV-10: batch & kedaluwarsa (FEFO + blokir lot kedaluwarsa)", async () => {
    const item = await createItem(admin, {
      sku: "SKU-LOT01",
      name: "Barang Batch",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "batch",
      categoryId: "cat-umum",
    })
    const party = await createParty(admin, {
      code: "SUP-LOT",
      name: "Pemasok Lot",
      type: "supplier",
    })

    const open = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-01",
      postingDate: "2026-12-01",
      reason: "Awal lot",
      lines: [
        {
          itemId: item.id,
          uomId: "uom-pcs",
          qty: "10.000000",
          unitCost: "1000.000000",
          batchCode: "L-EXPIRED",
          expiryDate: "2026-11-01",
          supplierId: party.id,
        },
        {
          itemId: item.id,
          uomId: "uom-pcs",
          qty: "10.000000",
          unitCost: "1000.000000",
          batchCode: "L-SOON",
          expiryDate: "2027-02-01",
          supplierId: party.id,
        },
        {
          itemId: item.id,
          uomId: "uom-pcs",
          qty: "10.000000",
          unitCost: "1000.000000",
          batchCode: "L-LATER",
          expiryDate: "2027-08-01",
          supplierId: party.id,
        },
      ],
    })
    await postStockDocument(gudang, open.id)

    const fefo = await getBatchFefoCandidates(gudang, item.id, whA.id, "2026-12-26")
    expect(fefo.map((b) => b.batchCode)).toEqual(["L-SOON", "L-LATER"])

    const expiredOut = await createStockDocument(gudang, {
      docType: "STOCK_ADJUSTMENT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-26",
      postingDate: "2026-12-26",
      reason: "Coba keluar lot kedaluwarsa",
      lines: [
        {
          itemId: item.id,
          uomId: "uom-pcs",
          qty: "-1.000000",
          unitCost: "0.000000",
          batchCode: "L-EXPIRED",
        },
      ],
    })
    await expect(postStockDocument(gudang, expiredOut.id)).rejects.toThrow(/kedaluwarsa/i)
  })

  it("INV-11: nomor seri unik (satu unit satu nomor, duplikat ditolak)", async () => {
    const item = await createItem(admin, {
      sku: "SKU-SER01",
      name: "Barang Seri",
      type: "stok",
      baseUomId: "uom-unit",
      trackingMode: "serial",
      categoryId: "cat-umum",
    })
    const open = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-01",
      postingDate: "2026-12-01",
      reason: "Awal seri",
      lines: [
        {
          itemId: item.id,
          uomId: "uom-unit",
          qty: "2.000000",
          unitCost: "500000.000000",
          serialCodes: ["SN-F1-001", "SN-F1-002"],
        },
      ],
    })
    await postStockDocument(gudang, open.id)

    const dup = await createStockDocument(gudang, {
      docType: "STOCK_ADJUSTMENT",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-02",
      postingDate: "2026-12-02",
      reason: "Duplikat seri",
      lines: [
        {
          itemId: item.id,
          uomId: "uom-unit",
          qty: "1.000000",
          unitCost: "500000.000000",
          serialCodes: ["SN-F1-001"],
        },
      ],
    })
    await expect(postStockDocument(gudang, dup.id)).rejects.toThrow(/duplikat|sudah ada/i)
  })

  it("AC-09: posting berulang dengan idempotency key sama menghasilkan 1 set ledger", async () => {
    const item = await createItem(admin, {
      sku: "SKU-AC09",
      name: "Barang AC09",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "none",
      categoryId: "cat-umum",
    })
    const doc = await createStockDocument(gudang, {
      docType: "OPENING_STOCK",
      branchId: "branch-jkt",
      warehouseId: whA.id,
      docDate: "2026-12-01",
      postingDate: "2026-12-01",
      reason: "Awal AC-09",
      lines: [{ itemId: item.id, uomId: "uom-pcs", qty: "5.000000", unitCost: "1000.000000" }],
    })

    const r1 = await postStockDocument(gudang, doc.id, "idem-ac09-key")
    const r2 = await postStockDocument(gudang, doc.id, "idem-ac09-key")

    expect(r1.number).toBe(r2.number)
    expect(r1.journalEntryId).toBe(r2.journalEntryId)

    const entries = await db.select().from(stockLedger).where(eq(stockLedger.docId, doc.id))
    expect(entries.length).toBe(1)
  })

  it("FIN-02, BR-08, FIN-14: jurnal manual tolak akun kontrol, posting & reversal seimbang", async () => {
    // BR-08: Tolak akun persediaan (acc-1310)
    await expect(
      createJournalDraft(admin, {
        branchId: "branch-jkt",
        docDate: "2026-12-10",
        postingDate: "2026-12-10",
        description: "Coba sentuh persediaan manual",
        lines: [
          { accountId: "acc-1310", branchId: "branch-jkt", debit: "10000.00", credit: "0.00" },
          { accountId: "acc-1110", branchId: "branch-jkt", debit: "0.00", credit: "10000.00" },
        ],
      }),
    ).rejects.toThrow(/kontrol|persediaan/i)

    // Jurnal manual valid + reversal (FIN-14)
    const draft = await createJournalDraft(admin, {
      branchId: "branch-jkt",
      docDate: "2026-12-10",
      postingDate: "2026-12-10",
      description: "Beban operasional contoh",
      lines: [
        { accountId: "acc-5300", branchId: "branch-jkt", debit: "250000.00", credit: "0.00" },
        { accountId: "acc-1120", branchId: "branch-jkt", debit: "0.00", credit: "250000.00" },
      ],
    })
    const posted = await postJournalDraft(admin, draft.id)
    expect(posted.status).toBe("posted")
    expect(posted.journalEntryId).toBeTruthy()

    const rev = await reverseJournalEntry(admin, draft.id, "Koreksi input salah")
    expect(rev.status).toBe("cancelled")
    expect(rev.reversalEntryId).toBeTruthy()

    const tb = await getTrialBalance(admin, { asOfDate: "2026-12-31" })
    expect(tb.totalDebit).toBe(tb.totalCredit)
  })

  it("AC-16: impor file saldo awal yang sama dua kali tidak membuat data dobel", async () => {
    const item = await createItem(admin, {
      sku: "SKU-IMP01",
      name: "Barang Impor",
      type: "stok",
      baseUomId: "uom-pcs",
      trackingMode: "none",
      categoryId: "cat-umum",
    })
    const csv = buildCsv(
      ["sku", "warehouse_code", "uom_code", "qty", "unit_cost", "posting_date"],
      [[item.sku, "TEST-GDA", "PCS", "7", "2000", "2026-12-01"]],
    )
    const buf = Buffer.from(csv, "utf8")

    const p1 = await previewOpeningStockImport(gudang, {
      branchId: "branch-jkt",
      fileName: "saldo-awal.csv",
      buffer: buf,
    })
    expect(p1.validRows).toBe(1)
    expect(p1.errorRows).toBe(0)
    const c1 = await commitImportBatch(gudang, p1.id)
    expect(c1.createdDocId).toBeTruthy()

    // Impor file yang sama kedua kali harus ditolak (anti dobel AC-16)
    await expect(
      previewOpeningStockImport(gudang, {
        branchId: "branch-jkt",
        fileName: "saldo-awal.csv",
        buffer: buf,
      }),
    ).rejects.toThrow(/sudah pernah diimpor|dobel/i)

    // Cek juga ekspor ExcelJS berjalan (ADM-12)
    const report = await getStockBalanceReport(gudang, { branchId: "branch-jkt" })
    const xlsx = await buildExcelBuffer(
      "Stok",
      ["SKU", "Barang", "Gudang", "Qty", "Nilai"],
      report.map((r) => [r.sku, r.itemName, r.warehouseCode, r.qty, r.value]),
    )
    expect(xlsx.length).toBeGreaterThan(100)
  })

  it("INV-T10: UPDATE/DELETE pada journal_entry, journal_line, dan stock_ledger ditolak role aplikasi", async () => {
    await expect(
      db.execute(sql`UPDATE journal_entry SET description = 'hack' WHERE id = (SELECT id FROM journal_entry LIMIT 1)`),
    ).rejects.toThrow()
    await expect(
      db.execute(sql`DELETE FROM journal_entry WHERE id = (SELECT id FROM journal_entry LIMIT 1)`),
    ).rejects.toThrow()
    await expect(
      db.execute(sql`UPDATE journal_line SET debit = 0 WHERE id = (SELECT id FROM journal_line LIMIT 1)`),
    ).rejects.toThrow()
    await expect(
      db.execute(sql`DELETE FROM journal_line WHERE id = (SELECT id FROM journal_line LIMIT 1)`),
    ).rejects.toThrow()
    await expect(
      db.execute(sql`UPDATE stock_ledger SET qty_delta = 0 WHERE id = (SELECT id FROM stock_ledger LIMIT 1)`),
    ).rejects.toThrow()
    await expect(
      db.execute(sql`DELETE FROM stock_ledger WHERE id = (SELECT id FROM stock_ledger LIMIT 1)`),
    ).rejects.toThrow()
  })

  it("INV-T01..T06, T08..T10: seluruh pemeriksaan invariant F0+F1 hijau setelah semua transaksi", async () => {
    const checks = await runAllInvariantChecks()
    for (const c of checks) {
      expect(c.ok, `${c.id} gagal: ${c.label} (${c.detail ?? c.violations})`).toBe(true)
    }
  })
})
