import crypto from "node:crypto"
import { and, asc, desc, eq, inArray, sql } from "drizzle-orm"
import { db, type DbExecutor, type DbTx } from "@/db"
import {
  batch,
  item,
  itemCategory,
  itemUom,
  serialNumber,
  stockBalance,
  stockBatchBalance,
  stockDocument,
  stockDocumentLine,
  stockLedger,
  stockTransfer,
  stockTransferLine,
  warehouse,
} from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { getMappedAccountId, writeJournalEntryInTx, type JournalLineInput } from "../accounting/service"
import { writeAuditLog } from "../shared/audit"
import { ConflictError, NotFoundError, ValidationError } from "../shared/errors"
import { executeIdempotent } from "../shared/idempotency"
import {
  addMoney,
  addQty,
  assertCostString,
  assertQtyString,
  cmpDecimal,
  divValueByQty,
  isNegativeDecimal,
  isPositiveDecimal,
  isZeroDecimal,
  mulQtyCost,
  mulQtyFactor,
  negMoney,
  negQty,
  subMoney,
  subQty,
  toDecimal,
} from "../shared/money"
import { allocateDocumentNumber } from "../system/numbering"
import { assertPeriodOpen } from "../system/period"

/**
 * Helper internal: resolve faktor konversi satuan per barang (MD-04).
 */
async function resolveConversionFactor(
  tx: DbTx,
  itemId: string,
  uomId: string,
): Promise<string> {
  const [it] = await tx.select().from(item).where(eq(item.id, itemId))
  if (!it) throw new ValidationError(`Barang ${itemId} tidak ditemukan.`)
  if (it.baseUomId === uomId) return "1.000000000"

  const [iu] = await tx
    .select()
    .from(itemUom)
    .where(and(eq(itemUom.itemId, itemId), eq(itemUom.uomId, uomId)))
  if (!iu) {
    throw new ValidationError(`Konversi satuan belum diatur untuk barang ${it.sku}.`)
  }
  return iu.conversionFactor
}

/**
 * Helper internal: kunci stock_balance berurutan (item_id, warehouse_id) FOR UPDATE (bagian 8.2).
 */
async function lockStockBalance(
  tx: DbTx,
  itemId: string,
  warehouseId: string,
) {
  await tx
    .insert(stockBalance)
    .values({
      itemId,
      warehouseId,
      qty: "0.000000",
      value: "0.00",
      reservedQty: "0.000000",
    })
    .onConflictDoNothing({ target: [stockBalance.itemId, stockBalance.warehouseId] })

  const locked = await tx.execute(sql`
    SELECT item_id, warehouse_id, qty::text AS qty, value::text AS value,
           reserved_qty::text AS reserved_qty, last_posting_date::text AS last_posting_date
    FROM stock_balance
    WHERE item_id = ${itemId} AND warehouse_id = ${warehouseId}
    FOR UPDATE
  `)
  return locked.rows[0] as {
    item_id: string
    warehouse_id: string
    qty: string
    value: string
    reserved_qty: string
    last_posting_date: string | null
  }
}

async function nextLedgerSeq(tx: DbTx, itemId: string, warehouseId: string): Promise<number> {
  const res = await tx.execute(sql`
    SELECT COALESCE(MAX(seq), 0)::int AS max_seq
    FROM stock_ledger
    WHERE item_id = ${itemId} AND warehouse_id = ${warehouseId}
  `)
  return Number((res.rows[0] as { max_seq: number }).max_seq) + 1
}

async function applyStockMovement(
  tx: DbTx,
  actor: Actor,
  params: {
    itemRow: typeof item.$inferSelect
    warehouseId: string
    branchId: string
    postingDate: string
    docType: string
    docId: string
    sourceLineId: string
    baseQtyDelta: string // positif masuk, negatif keluar
    incomingUnitCost?: string // wajib untuk masuk positif
    batchId?: string | null
    serialId?: string | null
    purpose?: "post" | "reverse"
    reversesId?: string | null
  },
): Promise<{ unitCost: string; valueDelta: string; ledgerId: string }> {
  const bal = await lockStockBalance(tx, params.itemRow.id, params.warehouseId)

  // BR-02: Posting stok bertanggal sebelum gerakan terakhir barang-gudang yang sama ditolak
  if (bal.last_posting_date && params.postingDate < bal.last_posting_date) {
    throw new ValidationError(
      `BR-02: Tanggal posting ${params.postingDate} mundur sebelum gerakan stok terakhir (${bal.last_posting_date}) untuk ${params.itemRow.sku}.`,
    )
  }

  let unitCost = "0.000000"
  let valueDelta = "0.00"
  const newQty = addQty(bal.qty, params.baseQtyDelta)

  // BR-01: Stok tidak boleh negatif
  if (isNegativeDecimal(newQty)) {
    throw new ValidationError(
      `BR-01: Stok tidak cukup untuk ${params.itemRow.sku} (tersedia ${bal.qty}, diminta ${params.baseQtyDelta}).`,
    )
  }

  let newValue = bal.value
  if (isPositiveDecimal(params.baseQtyDelta)) {
    unitCost = assertCostString(params.incomingUnitCost ?? "0.000000", "biaya satuan")
    valueDelta = mulQtyCost(params.baseQtyDelta, unitCost)
    newValue = addMoney(bal.value, valueDelta)
  } else if (isNegativeDecimal(params.baseQtyDelta)) {
    // BR-03 & INV-02: Rata-rata bergerak = value / qty; pengeluaran yang menghabiskan stok ambil seluruh sisa nilai
    const absOut = toDecimal(params.baseQtyDelta).abs().toFixed(6)
    if (isZeroDecimal(newQty)) {
      valueDelta = negMoney(bal.value)
      unitCost = divValueByQty(bal.value, absOut)
      newValue = "0.00"
    } else {
      unitCost = divValueByQty(bal.value, bal.qty)
      const outVal = mulQtyCost(absOut, unitCost)
      valueDelta = negMoney(outVal)
      newValue = subMoney(bal.value, outVal)
      if (isNegativeDecimal(newValue)) {
        valueDelta = negMoney(bal.value)
        newValue = "0.00"
      }
    }
  }

  const seq = await nextLedgerSeq(tx, params.itemRow.id, params.warehouseId)
  const ledgerId = `sl_${crypto.randomUUID()}`

  await tx.insert(stockLedger).values({
    id: ledgerId,
    itemId: params.itemRow.id,
    warehouseId: params.warehouseId,
    branchId: params.branchId,
    postingDate: params.postingDate,
    seq,
    docType: params.docType,
    docId: params.docId,
    sourceLineId: params.sourceLineId,
    qtyDelta: params.baseQtyDelta,
    unitCost,
    valueDelta,
    batchId: params.batchId ?? null,
    serialId: params.serialId ?? null,
    purpose: params.purpose ?? "post",
    reversesId: params.reversesId ?? null,
    createdBy: actor.id,
  })

  await tx
    .update(stockBalance)
    .set({
      qty: newQty,
      value: newValue,
      lastPostingDate: params.postingDate,
      updatedAt: new Date(),
    })
    .where(
      and(
        eq(stockBalance.itemId, params.itemRow.id),
        eq(stockBalance.warehouseId, params.warehouseId),
      ),
    )

  // Update batch balance jika terlacak batch (INV-10)
  if (params.batchId) {
    await tx
      .insert(stockBatchBalance)
      .values({
        itemId: params.itemRow.id,
        warehouseId: params.warehouseId,
        batchId: params.batchId,
        qty: "0.000000",
      })
      .onConflictDoNothing({
        target: [stockBatchBalance.itemId, stockBatchBalance.warehouseId, stockBatchBalance.batchId],
      })
    const [bb] = await tx
      .select()
      .from(stockBatchBalance)
      .where(
        and(
          eq(stockBatchBalance.itemId, params.itemRow.id),
          eq(stockBatchBalance.warehouseId, params.warehouseId),
          eq(stockBatchBalance.batchId, params.batchId),
        ),
      )
      .for("update")
    const nextBatchQty = addQty(bb?.qty ?? "0.000000", params.baseQtyDelta)
    if (isNegativeDecimal(nextBatchQty)) {
      throw new ValidationError(`Stok lot tidak cukup untuk ${params.itemRow.sku}.`)
    }
    await tx
      .update(stockBatchBalance)
      .set({ qty: nextBatchQty, updatedAt: new Date() })
      .where(
        and(
          eq(stockBatchBalance.itemId, params.itemRow.id),
          eq(stockBatchBalance.warehouseId, params.warehouseId),
          eq(stockBatchBalance.batchId, params.batchId),
        ),
      )
  }

  // Kunci satuan dasar barang setelah dipakai (MD-04)
  if (!params.itemRow.baseUomLocked) {
    await tx
      .update(item)
      .set({ baseUomLocked: true, updatedAt: new Date() })
      .where(eq(item.id, params.itemRow.id))
  }

  return { unitCost, valueDelta, ledgerId }
}

async function resolveInventoryAccountForItem(tx: DbTx, itemRow: typeof item.$inferSelect): Promise<string> {
  if (itemRow.categoryId) {
    const [cat] = await tx
      .select({ inv: itemCategory.inventoryAccountId })
      .from(itemCategory)
      .where(eq(itemCategory.id, itemRow.categoryId))
    if (cat?.inv) return cat.inv
  }
  return getMappedAccountId(tx, "inventory_default")
}

// ---- INV-03 (Saldo Awal), INV-04 (Penyesuaian), INV-06 (Stok Opname) ----
export interface StockDocLineInput {
  itemId: string
  uomId: string
  qty?: string
  countedQty?: string
  unitCost?: string
  batchCode?: string | null
  expiryDate?: string | null
  supplierId?: string | null
  serialCodes?: string[]
  reason?: string | null
  notes?: string | null
}

export async function listStockDocuments(
  actor: Actor,
  docType?: "OPENING_STOCK" | "STOCK_ADJUSTMENT" | "STOCK_COUNT",
  executor: DbExecutor = db,
) {
  authorize(actor, "inventory:view")
  if (actor.branchIds.length === 0) return []
  const cond = docType
    ? and(inArray(stockDocument.branchId, actor.branchIds), eq(stockDocument.docType, docType))
    : inArray(stockDocument.branchId, actor.branchIds)
  return executor.select().from(stockDocument).where(cond).orderBy(desc(stockDocument.createdAt)).limit(200)
}

export async function createStockDocument(
  actor: Actor,
  input: {
    docType: "OPENING_STOCK" | "STOCK_ADJUSTMENT" | "STOCK_COUNT"
    branchId: string
    warehouseId: string
    docDate: string
    postingDate: string
    reason?: string | null
    blindCount?: boolean
    notes?: string | null
    lines: StockDocLineInput[]
  },
) {
  authorize(actor, "inventory:create", input.branchId)
  if (input.lines.length === 0) {
    throw new ValidationError("Minimal 1 baris barang wajib diisi.")
  }
  if (input.docType === "STOCK_ADJUSTMENT" && !input.reason?.trim()) {
    throw new ValidationError("INV-04: Alasan penyesuaian stok wajib diisi.")
  }

  return db.transaction(async (tx: DbTx) => {
    const [wh] = await tx.select().from(warehouse).where(eq(warehouse.id, input.warehouseId))
    if (!wh || wh.branchId !== input.branchId) {
      throw new ValidationError("Gudang tidak ditemukan atau bukan milik cabang yang dipilih.")
    }

    const docId = `sd_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(stockDocument)
      .values({
        id: docId,
        docType: input.docType,
        branchId: input.branchId,
        warehouseId: input.warehouseId,
        docDate: input.docDate,
        postingDate: input.postingDate,
        status: input.docType === "STOCK_COUNT" ? "counting" : "draft",
        version: 1,
        reason: input.reason?.trim() || null,
        blindCount: input.blindCount ?? false,
        notes: input.notes?.trim() || null,
        createdBy: actor.id,
      })
      .returning()

    const lineValues = []
    for (let i = 0; i < input.lines.length; i++) {
      const l = input.lines[i]
      const factor = await resolveConversionFactor(tx, l.itemId, l.uomId)
      const rawQty =
        input.docType === "STOCK_COUNT"
          ? assertQtyString(l.countedQty ?? "0", "qty fisik")
          : assertQtyString(l.qty ?? "0", "qty")
      const baseQty = mulQtyFactor(rawQty, factor)
      const unitCost = assertCostString(l.unitCost ?? "0", "biaya satuan")

      lineValues.push({
        id: `sdl_${crypto.randomUUID()}`,
        docId,
        lineNo: i + 1,
        itemId: l.itemId,
        uomId: l.uomId,
        conversionFactor: factor,
        qty: rawQty,
        baseQty,
        systemQty: null,
        countedQty: input.docType === "STOCK_COUNT" ? baseQty : null,
        unitCost,
        totalValue: mulQtyCost(baseQty, unitCost),
        batchCode: l.batchCode?.trim() || null,
        expiryDate: l.expiryDate || null,
        supplierId: l.supplierId || null,
        serialCodesJson: l.serialCodes ?? [],
        reason: l.reason?.trim() || null,
        notes: l.notes?.trim() || null,
      })
    }

    await tx.insert(stockDocumentLine).values(lineValues)

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: `${input.docType.toLowerCase()}.create`,
      entity: "stock_document",
      entityId: docId,
      branchId: input.branchId,
      after: { id: docId, docType: input.docType, lines: lineValues.length },
    })

    return created
  })
}

export async function postStockDocument(
  actor: Actor,
  docId: string,
  idempotencyKey?: string | null,
) {
  return db.transaction(async (tx: DbTx) => {
    const result = await executeIdempotent(
      tx,
      {
        key: idempotencyKey,
        scope: `stock_document.post:${docId}`,
        actorId: actor.id,
        requestPayload: { docId },
      },
      async () => {
        const [doc] = await tx
          .select()
          .from(stockDocument)
          .where(eq(stockDocument.id, docId))
          .for("update")
        if (!doc) throw new NotFoundError("Dokumen stok tidak ditemukan.")
        authorize(actor, "inventory:post", doc.branchId)
        if (!["draft", "counting", "reviewed"].includes(doc.status)) {
          throw new ConflictError(`Dokumen sudah berstatus ${doc.status}.`)
        }

        const period = await assertPeriodOpen(doc.postingDate, tx)
        const lines = await tx
          .select()
          .from(stockDocumentLine)
          .where(eq(stockDocumentLine.docId, docId))
          .orderBy(asc(stockDocumentLine.itemId), asc(stockDocumentLine.lineNo))

        const itemIds = [...new Set(lines.map((l) => l.itemId))]
        const itemRows = await tx.select().from(item).where(inArray(item.id, itemIds))
        const itemMap = new Map(itemRows.map((i) => [i.id, i]))

        // Akumulasi nilai per akun persediaan untuk jurnal buku besar (INV-T06)
        const invValueByAccount = new Map<string, string>()

        for (const line of lines) {
          const itemRow = itemMap.get(line.itemId)
          if (!itemRow) throw new ValidationError("Barang tidak ditemukan.")
          if (itemRow.type !== "stok") {
            throw new ValidationError(`Barang jasa (${itemRow.sku}) tidak bisa masuk stock ledger.`)
          }

          let delta = line.baseQty
          if (doc.docType === "STOCK_COUNT") {
            const bal = await lockStockBalance(tx, itemRow.id, doc.warehouseId)
            const counted = line.countedQty ?? line.baseQty
            delta = subQty(counted, bal.qty)
            await tx
              .update(stockDocumentLine)
              .set({ systemQty: bal.qty, qty: delta, baseQty: delta })
              .where(eq(stockDocumentLine.id, line.id))
            if (isZeroDecimal(delta)) continue
          }

          if (doc.docType === "OPENING_STOCK" && !isPositiveDecimal(delta)) {
            throw new ValidationError("Saldo awal stok harus bernilai positif.")
          }

          // INV-10: Validasi & kelola batch jika mode tracking batch
          let batchId: string | null = line.batchId
          if (itemRow.trackingMode === "batch") {
            if (!line.batchCode) {
              throw new ValidationError(`INV-10: Barang ${itemRow.sku} wajib menyertakan nomor batch/lot.`)
            }
            const [existingBatch] = await tx
              .select()
              .from(batch)
              .where(and(eq(batch.itemId, itemRow.id), eq(batch.batchCode, line.batchCode)))

            if (isPositiveDecimal(delta)) {
              if (existingBatch) {
                batchId = existingBatch.id
              } else {
                const newBatchId = `bat_${crypto.randomUUID()}`
                await tx.insert(batch).values({
                  id: newBatchId,
                  itemId: itemRow.id,
                  batchCode: line.batchCode,
                  expiryDate: line.expiryDate ?? null,
                  supplierId: line.supplierId ?? null,
                  status: "active",
                })
                batchId = newBatchId
              }
            } else {
              if (!existingBatch) {
                throw new ValidationError(`INV-10: Batch ${line.batchCode} tidak ditemukan.`)
              }
              if (
                existingBatch.status !== "active" ||
                (existingBatch.expiryDate && existingBatch.expiryDate < doc.postingDate)
              ) {
                throw new ValidationError(
                  `INV-10: Lot ${existingBatch.batchCode} sudah kedaluwarsa atau diblokir.`,
                )
              }
              batchId = existingBatch.id
            }
          }

          // INV-11: Validasi nomor seri jika mode tracking serial
          const serialCodes = (line.serialCodesJson as string[]) ?? []
          if (itemRow.trackingMode === "serial") {
            const absQty = toDecimal(delta).abs()
            if (!absQty.isInteger() || absQty.toNumber() !== serialCodes.length) {
              throw new ValidationError(
                `INV-11: Jumlah nomor seri (${serialCodes.length}) harus sama dengan qty (${absQty.toFixed(0)}) untuk ${itemRow.sku}.`,
              )
            }

            if (isPositiveDecimal(delta)) {
              for (const sc of serialCodes) {
                const clean = sc.trim()
                if (!clean) throw new ValidationError("Nomor seri kosong tidak valid.")
                const existing = await tx
                  .select({ id: serialNumber.id })
                  .from(serialNumber)
                  .where(eq(serialNumber.serialCode, clean))
                if (existing.length > 0) {
                  throw new ConflictError(`INV-11: Nomor seri ${clean} sudah ada (duplikat ditolak).`)
                }
              }
              for (const sc of serialCodes) {
                const serId = `ser_${crypto.randomUUID()}`
                await tx.insert(serialNumber).values({
                  id: serId,
                  itemId: itemRow.id,
                  serialCode: sc.trim(),
                  warehouseId: doc.warehouseId,
                  batchId,
                  status: "in_stock",
                  sourceLineId: line.id,
                })
                const res = await applyStockMovement(tx, actor, {
                  itemRow,
                  warehouseId: doc.warehouseId,
                  branchId: doc.branchId,
                  postingDate: doc.postingDate,
                  docType: doc.docType,
                  docId: doc.id,
                  sourceLineId: line.id,
                  baseQtyDelta: "1.000000",
                  incomingUnitCost: line.unitCost,
                  batchId,
                  serialId: serId,
                })
                const invAcc = await resolveInventoryAccountForItem(tx, itemRow)
                invValueByAccount.set(invAcc, addMoney(invValueByAccount.get(invAcc) ?? "0.00", res.valueDelta))
              }
            } else {
              for (const sc of serialCodes) {
                const [ser] = await tx
                  .select()
                  .from(serialNumber)
                  .where(
                    and(
                      eq(serialNumber.serialCode, sc.trim()),
                      eq(serialNumber.itemId, itemRow.id),
                      eq(serialNumber.warehouseId, doc.warehouseId),
                      eq(serialNumber.status, "in_stock"),
                    ),
                  )
                  .for("update")
                if (!ser) {
                  throw new ValidationError(`INV-11: Nomor seri ${sc} tidak tersedia di gudang ini.`)
                }
                const res = await applyStockMovement(tx, actor, {
                  itemRow,
                  warehouseId: doc.warehouseId,
                  branchId: doc.branchId,
                  postingDate: doc.postingDate,
                  docType: doc.docType,
                  docId: doc.id,
                  sourceLineId: line.id,
                  baseQtyDelta: "-1.000000",
                  batchId: ser.batchId,
                  serialId: ser.id,
                })
                await tx
                  .update(serialNumber)
                  .set({ status: "issued", updatedAt: new Date() })
                  .where(eq(serialNumber.id, ser.id))
                const invAcc = await resolveInventoryAccountForItem(tx, itemRow)
                invValueByAccount.set(invAcc, addMoney(invValueByAccount.get(invAcc) ?? "0.00", res.valueDelta))
              }
            }
            continue
          }

          // Barang non-serial (none / batch)
          const move = await applyStockMovement(tx, actor, {
            itemRow,
            warehouseId: doc.warehouseId,
            branchId: doc.branchId,
            postingDate: doc.postingDate,
            docType: doc.docType,
            docId: doc.id,
            sourceLineId: line.id,
            baseQtyDelta: delta,
            incomingUnitCost: isPositiveDecimal(delta) ? line.unitCost : undefined,
            batchId,
          })

          const invAcc = await resolveInventoryAccountForItem(tx, itemRow)
          invValueByAccount.set(invAcc, addMoney(invValueByAccount.get(invAcc) ?? "0.00", move.valueDelta))
        }

        // Buat jurnal buku besar (INV-T06)
        const offsetKey = doc.docType === "OPENING_STOCK" ? "opening_equity" : "inventory_variance"
        const offsetAccId = await getMappedAccountId(tx, offsetKey)
        const journalLines: JournalLineInput[] = []
        let totalNet = "0.00"

        for (const [invAccId, val] of invValueByAccount.entries()) {
          if (isZeroDecimal(val)) continue
          totalNet = addMoney(totalNet, val)
          if (isPositiveDecimal(val)) {
            journalLines.push({
              accountId: invAccId,
              branchId: doc.branchId,
              debit: val,
              credit: "0.00",
              description: `${doc.docType} ${doc.reason ?? ""}`.trim(),
            })
          } else {
            const absVal = toDecimal(val).abs().toFixed(2)
            journalLines.push({
              accountId: invAccId,
              branchId: doc.branchId,
              debit: "0.00",
              credit: absVal,
              description: `${doc.docType} ${doc.reason ?? ""}`.trim(),
            })
          }
        }

        let journalEntryId: string | null = null
        if (!isZeroDecimal(totalNet)) {
          if (isPositiveDecimal(totalNet)) {
            journalLines.push({
              accountId: offsetAccId,
              branchId: doc.branchId,
              debit: "0.00",
              credit: totalNet,
              description: `Lawan ${doc.docType}`,
            })
          } else {
            const absVal = toDecimal(totalNet).abs().toFixed(2)
            journalLines.push({
              accountId: offsetAccId,
              branchId: doc.branchId,
              debit: absVal,
              credit: "0.00",
              description: `Lawan ${doc.docType}`,
            })
          }

          const je = await writeJournalEntryInTx(tx, actor, {
            docType: doc.docType,
            branchId: doc.branchId,
            postingDate: doc.postingDate,
            periodId: period.id,
            sourceType: doc.docType,
            sourceId: doc.id,
            purpose: "post",
            description: `${doc.docType}: ${doc.reason ?? doc.id}`,
            lines: journalLines,
          })
          journalEntryId = je.id
        }

        const number = await allocateDocumentNumber(tx, {
          docType: doc.docType,
          branchId: doc.branchId,
          postingDate: doc.postingDate,
        })

        const [updated] = await tx
          .update(stockDocument)
          .set({
            status: "posted",
            number,
            periodId: period.id,
            journalEntryId,
            version: doc.version + 1,
            postedBy: actor.id,
            postedAt: new Date(),
            updatedAt: new Date(),
          })
          .where(eq(stockDocument.id, docId))
          .returning()

        await writeAuditLog(tx, {
          actorId: actor.id,
          actorEmail: actor.email,
          action: `${doc.docType.toLowerCase()}.post`,
          entity: "stock_document",
          entityId: docId,
          branchId: doc.branchId,
          after: { status: "posted", number, journalEntryId },
        })

        return updated
      },
    )
    return result.data
  })
}

// ---- INV-05: Transfer Dua Langkah (Kirim -> Dalam Perjalanan -> Terima) ----
export async function listStockTransfers(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "inventory:view")
  if (actor.branchIds.length === 0) return []
  return executor
    .select()
    .from(stockTransfer)
    .where(inArray(stockTransfer.branchId, actor.branchIds))
    .orderBy(desc(stockTransfer.createdAt))
    .limit(200)
}

export async function createStockTransfer(
  actor: Actor,
  input: {
    branchId: string
    fromWarehouseId: string
    transitWarehouseId: string
    toWarehouseId: string
    docDate: string
    notes?: string | null
    lines: Array<{
      itemId: string
      uomId: string
      qty: string
      batchId?: string | null
      serialCodes?: string[]
      notes?: string | null
    }>
  },
) {
  authorize(actor, "inventory:create", input.branchId)
  if (input.fromWarehouseId === input.toWarehouseId) {
    throw new ValidationError("Gudang asal dan tujuan tidak boleh sama.")
  }
  if (input.lines.length === 0) {
    throw new ValidationError("Minimal 1 baris barang wajib diisi.")
  }

  return db.transaction(async (tx: DbTx) => {
    const id = `trf_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(stockTransfer)
      .values({
        id,
        branchId: input.branchId,
        fromWarehouseId: input.fromWarehouseId,
        transitWarehouseId: input.transitWarehouseId,
        toWarehouseId: input.toWarehouseId,
        docDate: input.docDate,
        status: "draft",
        version: 1,
        notes: input.notes?.trim() || null,
        createdBy: actor.id,
      })
      .returning()

    const lineValues = []
    for (let i = 0; i < input.lines.length; i++) {
      const l = input.lines[i]
      const factor = await resolveConversionFactor(tx, l.itemId, l.uomId)
      const qty = assertQtyString(l.qty, "qty transfer")
      if (!isPositiveDecimal(qty)) throw new ValidationError("Qty transfer harus > 0.")
      const baseQty = mulQtyFactor(qty, factor)
      lineValues.push({
        id: `trfl_${crypto.randomUUID()}`,
        transferId: id,
        lineNo: i + 1,
        itemId: l.itemId,
        uomId: l.uomId,
        conversionFactor: factor,
        qty,
        baseQty,
        receivedQty: "0.000000",
        discrepancyQty: baseQty,
        unitCost: "0.000000",
        batchId: l.batchId ?? null,
        serialCodesJson: l.serialCodes ?? [],
        notes: l.notes?.trim() || null,
      })
    }

    const lines = await tx.insert(stockTransferLine).values(lineValues).returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "stock_transfer.create",
      entity: "stock_transfer",
      entityId: id,
      branchId: input.branchId,
      after: { id, lines: lines.length },
    })

    return { ...created, lines }
  })
}

export async function dispatchStockTransfer(
  actor: Actor,
  transferId: string,
  dispatchDate: string,
  idempotencyKey?: string | null,
) {
  return db.transaction(async (tx: DbTx) => {
    const res = await executeIdempotent(
      tx,
      {
        key: idempotencyKey,
        scope: `stock_transfer.dispatch:${transferId}`,
        actorId: actor.id,
        requestPayload: { transferId, dispatchDate },
      },
      async () => {
        const [trf] = await tx
          .select()
          .from(stockTransfer)
          .where(eq(stockTransfer.id, transferId))
          .for("update")
        if (!trf) throw new NotFoundError("Transfer stok tidak ditemukan.")
        authorize(actor, "inventory:post", trf.branchId)
        if (trf.status !== "draft") {
          throw new ConflictError(`Transfer tidak bisa dikirim dari status ${trf.status}.`)
        }
        const period = await assertPeriodOpen(dispatchDate, tx)
        const lines = await tx
          .select()
          .from(stockTransferLine)
          .where(eq(stockTransferLine.transferId, transferId))
          .orderBy(asc(stockTransferLine.itemId), asc(stockTransferLine.lineNo))

        const itemIds = [...new Set(lines.map((l) => l.itemId))]
        const itemRows = await tx.select().from(item).where(inArray(item.id, itemIds))
        const itemMap = new Map(itemRows.map((i) => [i.id, i]))

        const transitAccId = await getMappedAccountId(tx, "inventory_transit")
        const fromAccTotals = new Map<string, string>()
        let totalTransitValue = "0.00"

        for (const l of lines) {
          const itemRow = itemMap.get(l.itemId)!
          // 1) Keluar dari gudang asal
          const outMove = await applyStockMovement(tx, actor, {
            itemRow,
            warehouseId: trf.fromWarehouseId,
            branchId: trf.branchId,
            postingDate: dispatchDate,
            docType: "STOCK_TRANSFER_OUT",
            docId: trf.id,
            sourceLineId: l.id,
            baseQtyDelta: negQty(l.baseQty),
            batchId: l.batchId,
          })
          // 2) Masuk ke gudang transit (dalam perjalanan)
          await applyStockMovement(tx, actor, {
            itemRow,
            warehouseId: trf.transitWarehouseId,
            branchId: trf.branchId,
            postingDate: dispatchDate,
            docType: "STOCK_TRANSFER_TRANSIT_IN",
            docId: trf.id,
            sourceLineId: l.id,
            baseQtyDelta: l.baseQty,
            incomingUnitCost: outMove.unitCost,
            batchId: l.batchId,
          })

          await tx
            .update(stockTransferLine)
            .set({ unitCost: outMove.unitCost })
            .where(eq(stockTransferLine.id, l.id))

          const absVal = toDecimal(outMove.valueDelta).abs().toFixed(2)
          totalTransitValue = addMoney(totalTransitValue, absVal)
          const invAcc = await resolveInventoryAccountForItem(tx, itemRow)
          fromAccTotals.set(invAcc, addMoney(fromAccTotals.get(invAcc) ?? "0.00", absVal))
        }

        const jLines: JournalLineInput[] = []
        if (isPositiveDecimal(totalTransitValue)) {
          jLines.push({
            accountId: transitAccId,
            branchId: trf.branchId,
            debit: totalTransitValue,
            credit: "0.00",
            description: "Kirim transfer ke transit",
          })
          for (const [accId, val] of fromAccTotals.entries()) {
            jLines.push({
              accountId: accId,
              branchId: trf.branchId,
              debit: "0.00",
              credit: val,
              description: "Kirim transfer dari gudang asal",
            })
          }
        }

        let dispatchJournalId: string | null = null
        if (jLines.length >= 2) {
          const je = await writeJournalEntryInTx(tx, actor, {
            docType: "STOCK_TRANSFER",
            branchId: trf.branchId,
            postingDate: dispatchDate,
            periodId: period.id,
            sourceType: "STOCK_TRANSFER",
            sourceId: trf.id,
            purpose: "post",
            description: `Transfer keluar ${trf.notes ?? trf.id}`,
            lines: jLines,
          })
          dispatchJournalId = je.id
        }

        const number = await allocateDocumentNumber(tx, {
          docType: "STOCK_TRANSFER",
          branchId: trf.branchId,
          postingDate: dispatchDate,
        })

        const [updated] = await tx
          .update(stockTransfer)
          .set({
            status: "in_transit",
            number,
            dispatchDate,
            periodId: period.id,
            dispatchJournalId,
            version: trf.version + 1,
            dispatchedBy: actor.id,
            dispatchedAt: new Date(),
            updatedAt: new Date(),
          })
          .where(eq(stockTransfer.id, transferId))
          .returning()

        await writeAuditLog(tx, {
          actorId: actor.id,
          actorEmail: actor.email,
          action: "stock_transfer.dispatch",
          entity: "stock_transfer",
          entityId: transferId,
          branchId: trf.branchId,
          after: { status: "in_transit", number },
        })
        return updated
      },
    )
    return res.data
  })
}

export async function receiveStockTransfer(
  actor: Actor,
  input: {
    transferId: string
    receiveDate: string
    lines: Array<{ lineId: string; receivedQty: string }>
    idempotencyKey?: string | null
  },
) {
  return db.transaction(async (tx: DbTx) => {
    const res = await executeIdempotent(
      tx,
      {
        key: input.idempotencyKey,
        scope: `stock_transfer.receive:${input.transferId}`,
        actorId: actor.id,
        requestPayload: input,
      },
      async () => {
        const [trf] = await tx
          .select()
          .from(stockTransfer)
          .where(eq(stockTransfer.id, input.transferId))
          .for("update")
        if (!trf) throw new NotFoundError("Transfer stok tidak ditemukan.")
        authorize(actor, "inventory:post", trf.branchId)
        if (!["in_transit", "partially_received"].includes(trf.status)) {
          throw new ConflictError(`Transfer tidak bisa diterima dari status ${trf.status}.`)
        }
        const period = await assertPeriodOpen(input.receiveDate, tx)

        const lines = await tx
          .select()
          .from(stockTransferLine)
          .where(eq(stockTransferLine.transferId, trf.id))
          .orderBy(asc(stockTransferLine.itemId))
        const lineMap = new Map(lines.map((l) => [l.id, l]))

        const itemIds = [...new Set(lines.map((l) => l.itemId))]
        const itemRows = await tx.select().from(item).where(inArray(item.id, itemIds))
        const itemMap = new Map(itemRows.map((i) => [i.id, i]))

        const transitAccId = await getMappedAccountId(tx, "inventory_transit")
        const toAccTotals = new Map<string, string>()
        let totalReceivedValue = "0.00"

        for (const reqLine of input.lines) {
          const line = lineMap.get(reqLine.lineId)
          if (!line) throw new ValidationError(`Baris transfer ${reqLine.lineId} tidak ditemukan.`)
          const recvQty = assertQtyString(reqLine.receivedQty, "qty diterima")
          if (!isPositiveDecimal(recvQty)) continue

          const remaining = subQty(line.baseQty, line.receivedQty)
          if (cmpDecimal(recvQty, remaining) > 0) {
            throw new ValidationError(
              `BR-06: Qty diterima (${recvQty}) melebihi sisa dalam perjalanan (${remaining}).`,
            )
          }

          const itemRow = itemMap.get(line.itemId)!
          // 1) Keluar dari transit
          const transitOut = await applyStockMovement(tx, actor, {
            itemRow,
            warehouseId: trf.transitWarehouseId,
            branchId: trf.branchId,
            postingDate: input.receiveDate,
            docType: "STOCK_TRANSFER_TRANSIT_OUT",
            docId: trf.id,
            sourceLineId: line.id,
            baseQtyDelta: negQty(recvQty),
            batchId: line.batchId,
          })
          // 2) Masuk ke gudang tujuan
          await applyStockMovement(tx, actor, {
            itemRow,
            warehouseId: trf.toWarehouseId,
            branchId: trf.branchId,
            postingDate: input.receiveDate,
            docType: "STOCK_TRANSFER_IN",
            docId: trf.id,
            sourceLineId: line.id,
            baseQtyDelta: recvQty,
            incomingUnitCost: transitOut.unitCost,
            batchId: line.batchId,
          })

          const newReceived = addQty(line.receivedQty, recvQty)
          const newDisc = subQty(line.baseQty, newReceived)
          await tx
            .update(stockTransferLine)
            .set({ receivedQty: newReceived, discrepancyQty: newDisc })
            .where(eq(stockTransferLine.id, line.id))

          const absVal = toDecimal(transitOut.valueDelta).abs().toFixed(2)
          totalReceivedValue = addMoney(totalReceivedValue, absVal)
          const invAcc = await resolveInventoryAccountForItem(tx, itemRow)
          toAccTotals.set(invAcc, addMoney(toAccTotals.get(invAcc) ?? "0.00", absVal))
        }

        // Jurnal terima dari transit
        const jLines: JournalLineInput[] = []
        if (isPositiveDecimal(totalReceivedValue)) {
          for (const [accId, val] of toAccTotals.entries()) {
            jLines.push({
              accountId: accId,
              branchId: trf.branchId,
              debit: val,
              credit: "0.00",
              description: "Terima transfer di gudang tujuan",
            })
          }
          jLines.push({
            accountId: transitAccId,
            branchId: trf.branchId,
            debit: "0.00",
            credit: totalReceivedValue,
            description: "Selesai dari transit",
          })
        }

        let receiveJournalId: string | null = trf.receiveJournalId
        if (jLines.length >= 2) {
          const je = await writeJournalEntryInTx(tx, actor, {
            docType: "STOCK_TRANSFER",
            branchId: trf.branchId,
            postingDate: input.receiveDate,
            periodId: period.id,
            sourceType: "STOCK_TRANSFER_RECEIVE",
            sourceId: `${trf.id}:${crypto.randomUUID().slice(0, 8)}`,
            purpose: "post",
            description: `Transfer terima ${trf.number ?? trf.id}`,
            lines: jLines,
          })
          receiveJournalId = je.id
        }

        // Hitung status apakah semua sudah diterima atau masih ada selisih dalam perjalanan
        const updatedLines = await tx
          .select()
          .from(stockTransferLine)
          .where(eq(stockTransferLine.transferId, trf.id))
        const allReceived = updatedLines.every((l) => isZeroDecimal(l.discrepancyQty))
        const nextStatus = allReceived ? "received" : "partially_received"

        const [updated] = await tx
          .update(stockTransfer)
          .set({
            status: nextStatus,
            receiveDate: input.receiveDate,
            receiveJournalId,
            version: trf.version + 1,
            receivedBy: actor.id,
            receivedAt: new Date(),
            updatedAt: new Date(),
          })
          .where(eq(stockTransfer.id, trf.id))
          .returning()

        await writeAuditLog(tx, {
          actorId: actor.id,
          actorEmail: actor.email,
          action: "stock_transfer.receive",
          entity: "stock_transfer",
          entityId: trf.id,
          branchId: trf.branchId,
          after: { status: nextStatus, receiveDate: input.receiveDate },
        })
        return updated
      },
    )
    return res.data
  })
}

// ---- INV-07: Kartu Stok ----
export async function getStockCard(
  actor: Actor,
  filter: { itemId: string; warehouseId?: string | null },
  executor: DbExecutor = db,
) {
  authorize(actor, "inventory:view")
  const cond = filter.warehouseId
    ? and(
        eq(stockLedger.itemId, filter.itemId),
        eq(stockLedger.warehouseId, filter.warehouseId),
        inArray(stockLedger.branchId, actor.branchIds),
      )
    : and(
        eq(stockLedger.itemId, filter.itemId),
        inArray(stockLedger.branchId, actor.branchIds),
      )

  return executor
    .select({
      id: stockLedger.id,
      postingDate: stockLedger.postingDate,
      seq: stockLedger.seq,
      docType: stockLedger.docType,
      docId: stockLedger.docId,
      warehouseCode: warehouse.code,
      qtyDelta: stockLedger.qtyDelta,
      unitCost: stockLedger.unitCost,
      valueDelta: stockLedger.valueDelta,
      batchId: stockLedger.batchId,
      serialId: stockLedger.serialId,
    })
    .from(stockLedger)
    .innerJoin(warehouse, eq(warehouse.id, stockLedger.warehouseId))
    .where(cond)
    .orderBy(asc(stockLedger.postingDate), asc(stockLedger.seq))
}

// ---- RPT-04: Laporan Stok dan Nilai ----
export async function getStockBalanceReport(
  actor: Actor,
  options: { branchId?: string | null; warehouseId?: string | null } = {},
  executor: DbExecutor = db,
) {
  authorize(actor, "inventory:view", options.branchId ?? undefined)
  if (actor.branchIds.length === 0) return []

  const branchCondition = options.branchId
    ? eq(warehouse.branchId, options.branchId)
    : inArray(warehouse.branchId, actor.branchIds)
  const whereClause = options.warehouseId
    ? and(branchCondition, eq(stockBalance.warehouseId, options.warehouseId))
    : branchCondition

  const rows = await executor
    .select({
      itemId: item.id,
      sku: item.sku,
      itemName: item.name,
      trackingMode: item.trackingMode,
      warehouseId: warehouse.id,
      warehouseCode: warehouse.code,
      warehouseName: warehouse.name,
      warehouseType: warehouse.type,
      branchId: warehouse.branchId,
      qty: stockBalance.qty,
      value: stockBalance.value,
      reservedQty: stockBalance.reservedQty,
    })
    .from(stockBalance)
    .innerJoin(item, eq(item.id, stockBalance.itemId))
    .innerJoin(warehouse, eq(warehouse.id, stockBalance.warehouseId))
    .where(whereClause)
    .orderBy(asc(item.sku), asc(warehouse.code))

  return rows.map((r) => ({
    ...r,
    avgCost: isZeroDecimal(r.qty) ? "0.000000" : divValueByQty(r.value, r.qty),
  }))
}

// ---- INV-10: Kandidat FEFO (blokir lot kedaluwarsa) ----
export async function getBatchFefoCandidates(
  actor: Actor,
  itemId: string,
  warehouseId: string,
  asOfDate: string,
  executor: DbExecutor = db,
) {
  authorize(actor, "inventory:view")
  const rows = await executor
    .select({
      batchId: batch.id,
      batchCode: batch.batchCode,
      expiryDate: batch.expiryDate,
      status: batch.status,
      qty: stockBatchBalance.qty,
    })
    .from(stockBatchBalance)
    .innerJoin(batch, eq(batch.id, stockBatchBalance.batchId))
    .where(
      and(
        eq(stockBatchBalance.itemId, itemId),
        eq(stockBatchBalance.warehouseId, warehouseId),
        eq(batch.status, "active"),
      ),
    )
    .orderBy(asc(batch.expiryDate), asc(batch.batchCode))

  return rows.filter(
    (r) => isPositiveDecimal(r.qty) && (!r.expiryDate || r.expiryDate >= asOfDate),
  )
}
