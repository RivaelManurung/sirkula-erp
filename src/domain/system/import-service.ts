import crypto from "node:crypto"
import { desc, eq, inArray } from "drizzle-orm"
import { db, type DbExecutor, type DbTx } from "@/db"
import { importBatch, item, uom, warehouse } from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { writeAuditLog } from "../shared/audit"
import { ConflictError, NotFoundError, ValidationError } from "../shared/errors"
import { parseCsvRows, parseExcelBuffer } from "../shared/excel"
import { assertCostString, assertQtyString, isPositiveDecimal } from "../shared/money"
import { createStockDocument } from "../inventory/service"

export interface ImportRowError {
  row: number
  message: string
}

export interface OpeningStockImportRow {
  row: number
  sku: string
  itemId: string
  warehouseCode: string
  warehouseId: string
  uomCode: string
  uomId: string
  qty: string
  unitCost: string
  postingDate: string
  batchCode?: string | null
  expiryDate?: string | null
}

/**
 * ADM-11 & AC-16 & BR-12: Pratinjau impor saldo awal stok (CSV/Excel).
 * Anti-dobel lewat SHA-256 hash berkas (unik per entitas).
 * Commit selalu menghasilkan draft dokumen (BR-12), tidak menulis ledger langsung.
 */
export async function previewOpeningStockImport(
  actor: Actor,
  input: { branchId: string; fileName: string; buffer: Buffer },
) {
  authorize(actor, "inventory:create", input.branchId)
  const fileHash = crypto.createHash("sha256").update(input.buffer).digest("hex")

  const existing = await db
    .select({ id: importBatch.id, status: importBatch.status })
    .from(importBatch)
    .where(eq(importBatch.fileHash, fileHash))
  if (existing.length > 0) {
    throw new ConflictError(
      "AC-16: Berkas ini sudah pernah diimpor sebelumnya (dobel ditolak).",
      "DUPLICATE_IMPORT",
    )
  }

  const lower = input.fileName.toLowerCase()
  const parsed = lower.endsWith(".xlsx")
    ? await parseExcelBuffer(input.buffer)
    : parseCsvRows(input.buffer.toString("utf8"))

  if (parsed.rows.length === 0) {
    throw new ValidationError("Berkas impor kosong atau tidak memiliki baris data.")
  }

  const [items, warehouses, uoms] = await Promise.all([
    db.select().from(item),
    db.select().from(warehouse).where(eq(warehouse.branchId, input.branchId)),
    db.select().from(uom),
  ])
  const itemBySku = new Map(items.map((i) => [i.sku.toUpperCase(), i]))
  const whByCode = new Map(warehouses.map((w) => [w.code.toUpperCase(), w]))
  const uomByCode = new Map(uoms.map((u) => [u.code.toUpperCase(), u]))

  const valid: OpeningStockImportRow[] = []
  const errors: ImportRowError[] = []

  for (let idx = 0; idx < parsed.rows.length; idx++) {
    const rowNum = idx + 2
    const r = parsed.rows[idx]
    const sku = (r.sku ?? "").toUpperCase()
    const whCode = (r.warehouse_code ?? "").toUpperCase()
    const uomCode = (r.uom_code ?? "").toUpperCase()
    const postingDate = (r.posting_date ?? "").trim()

    const it = itemBySku.get(sku)
    if (!it) {
      errors.push({ row: rowNum, message: `SKU "${sku}" tidak ditemukan.` })
      continue
    }
    const wh = whByCode.get(whCode)
    if (!wh) {
      errors.push({ row: rowNum, message: `Gudang "${whCode}" tidak ditemukan di cabang ini.` })
      continue
    }
    const u = uomByCode.get(uomCode)
    if (!u) {
      errors.push({ row: rowNum, message: `Satuan "${uomCode}" tidak ditemukan.` })
      continue
    }
    if (!/^\d{4}-\d{2}-\d{2}$/.test(postingDate)) {
      errors.push({ row: rowNum, message: `Tanggal posting "${postingDate}" harus YYYY-MM-DD.` })
      continue
    }

    let qty = "0"
    let unitCost = "0"
    try {
      qty = assertQtyString(r.qty ?? "", "qty")
      if (!isPositiveDecimal(qty)) throw new Error("qty harus > 0")
      unitCost = assertCostString(r.unit_cost ?? "0", "unit_cost")
    } catch (e) {
      errors.push({ row: rowNum, message: e instanceof Error ? e.message : String(e) })
      continue
    }

    valid.push({
      row: rowNum,
      sku: it.sku,
      itemId: it.id,
      warehouseCode: wh.code,
      warehouseId: wh.id,
      uomCode: u.code,
      uomId: u.id,
      qty,
      unitCost,
      postingDate,
      batchCode: r.batch_code?.trim() || null,
      expiryDate: r.expiry_date?.trim() || null,
    })
  }

  const id = `imp_${crypto.randomUUID()}`
  const [batchRecord] = await db
    .insert(importBatch)
    .values({
      id,
      entity: "OPENING_STOCK",
      branchId: input.branchId,
      fileName: input.fileName,
      fileHash,
      status: errors.length === 0 ? "previewed" : "failed",
      totalRows: parsed.rows.length,
      validRows: valid.length,
      errorRows: errors.length,
      previewJson: valid,
      errorsJson: errors,
      createdBy: actor.id,
    })
    .returning()

  await writeAuditLog(db, {
    actorId: actor.id,
    actorEmail: actor.email,
    action: "import.preview",
    entity: "import_batch",
    entityId: id,
    branchId: input.branchId,
    after: { fileName: input.fileName, totalRows: parsed.rows.length, validRows: valid.length, errorRows: errors.length },
  })

  return batchRecord
}

/**
 * Commit all-or-nothing: hanya diizinkan bila errorRows = 0.
 * Menghasilkan draft stock_document (OPENING_STOCK) sesuai BR-12.
 */
export async function commitImportBatch(actor: Actor, batchId: string) {
  const [imp] = await db.select().from(importBatch).where(eq(importBatch.id, batchId))
  if (!imp) throw new NotFoundError("Batch impor tidak ditemukan.")
  authorize(actor, "inventory:create", imp.branchId ?? undefined)

  if (imp.status === "committed") {
    throw new ConflictError("Batch impor ini sudah pernah di-commit.")
  }
  if (imp.errorRows > 0 || imp.status === "failed") {
    throw new ValidationError("Impor gagal: masih ada baris error. Perbaiki berkas lalu unggah ulang.")
  }

  const rows = imp.previewJson as OpeningStockImportRow[]
  if (rows.length === 0) {
    throw new ValidationError("Tidak ada baris valid untuk di-commit.")
  }

  const first = rows[0]
  const doc = await createStockDocument(actor, {
    docType: "OPENING_STOCK",
    branchId: imp.branchId!,
    warehouseId: first.warehouseId,
    docDate: first.postingDate,
    postingDate: first.postingDate,
    reason: `Impor saldo awal (${imp.fileName})`,
    lines: rows.map((r) => ({
      itemId: r.itemId,
      uomId: r.uomId,
      qty: r.qty,
      unitCost: r.unitCost,
      batchCode: r.batchCode,
      expiryDate: r.expiryDate,
    })),
  })

  return db.transaction(async (tx: DbTx) => {
    const [updated] = await tx
      .update(importBatch)
      .set({
        status: "committed",
        createdDocId: doc.id,
        committedBy: actor.id,
        committedAt: new Date(),
      })
      .where(eq(importBatch.id, batchId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "import.commit",
      entity: "import_batch",
      entityId: batchId,
      branchId: imp.branchId ?? null,
      after: { status: "committed", createdDocId: doc.id },
    })
    return updated
  })
}

export async function listImportBatches(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "inventory:view")
  if (actor.branchIds.length === 0) return []
  return executor
    .select()
    .from(importBatch)
    .where(inArray(importBatch.branchId, actor.branchIds))
    .orderBy(desc(importBatch.createdAt))
    .limit(50)
}
