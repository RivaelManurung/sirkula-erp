import crypto from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import { and, asc, desc, eq, inArray } from "drizzle-orm"
import { db, type DbExecutor, type DbTx } from "@/db"
import {
  attachment,
  dimension,
  item,
  itemBarcode,
  itemCategory,
  itemUom,
  party,
  partyAddress,
  partyContact,
  paymentTerm,
  taxCode,
  taxRate,
  uom,
  warehouse,
} from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { writeAuditLog } from "../shared/audit"
import { ConflictError, NotFoundError, ValidationError } from "../shared/errors"
import { assertFactorString, assertMoneyString, assertQtyString } from "../shared/money"

// ---- MD-02: Gudang ----
export async function listWarehouses(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "inventory:view")
  if (actor.branchIds.length === 0) return []
  return executor
    .select()
    .from(warehouse)
    .where(inArray(warehouse.branchId, actor.branchIds))
    .orderBy(asc(warehouse.code))
}

export async function createWarehouse(
  actor: Actor,
  input: {
    code: string
    name: string
    branchId: string
    type?: "biasa" | "transit" | "karantina"
    address?: string
  },
) {
  authorize(actor, "inventory:create", input.branchId)
  const code = input.code.trim().toUpperCase()
  if (!code || !input.name.trim()) {
    throw new ValidationError("Kode dan nama gudang wajib diisi.")
  }

  return db.transaction(async (tx: DbTx) => {
    const id = `wh_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(warehouse)
      .values({
        id,
        code,
        name: input.name.trim(),
        branchId: input.branchId,
        type: input.type ?? "biasa",
        address: input.address?.trim() || null,
        active: true,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "warehouse.create",
      entity: "warehouse",
      entityId: id,
      branchId: input.branchId,
      after: created,
    })
    return created
  })
}

// ---- MD-04: Satuan & Kategori ----
export async function listUoms(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "items:view")
  return executor.select().from(uom).orderBy(asc(uom.code))
}

export async function listItemCategories(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "items:view")
  return executor.select().from(itemCategory).orderBy(asc(itemCategory.code))
}

// ---- MD-03, MD-04, MD-05: Barang, Konversi Satuan, Barcode ----
export async function listItems(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "items:view")
  return executor.select().from(item).orderBy(asc(item.sku))
}

export async function getItemDetail(actor: Actor, itemId: string, executor: DbExecutor = db) {
  authorize(actor, "items:view")
  const [row] = await executor.select().from(item).where(eq(item.id, itemId))
  if (!row) throw new NotFoundError("Barang tidak ditemukan.")
  const [uoms, barcodes] = await Promise.all([
    executor.select().from(itemUom).where(eq(itemUom.itemId, itemId)),
    executor.select().from(itemBarcode).where(eq(itemBarcode.itemId, itemId)),
  ])
  return { ...row, uoms, barcodes }
}

export async function createItem(
  actor: Actor,
  input: {
    sku: string
    name: string
    categoryId?: string | null
    type?: "stok" | "jasa"
    baseUomId: string
    trackingMode?: "none" | "batch" | "serial"
    taxCodeId?: string | null
    minStock?: string
    description?: string | null
  },
) {
  authorize(actor, "items:create")
  const sku = input.sku.trim().toUpperCase()
  if (!sku || !input.name.trim()) {
    throw new ValidationError("SKU dan nama barang wajib diisi.")
  }
  const minStock = input.minStock ? assertQtyString(input.minStock, "stok minimum") : "0.000000"

  return db.transaction(async (tx: DbTx) => {
    const id = `item_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(item)
      .values({
        id,
        sku,
        name: input.name.trim(),
        categoryId: input.categoryId || null,
        type: input.type ?? "stok",
        baseUomId: input.baseUomId,
        trackingMode: input.trackingMode ?? "none",
        taxCodeId: input.taxCodeId || null,
        minStock,
        description: input.description?.trim() || null,
        baseUomLocked: false,
        active: true,
      })
      .returning()

    // Base UOM selalu terdaftar dengan faktor 1
    await tx.insert(itemUom).values({
      id: `iu_${crypto.randomUUID()}`,
      itemId: id,
      uomId: input.baseUomId,
      conversionFactor: "1.000000000",
      isBase: true,
    })

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "item.create",
      entity: "item",
      entityId: id,
      after: created,
    })
    return created
  })
}

export async function addItemUomConversion(
  actor: Actor,
  input: { itemId: string; uomId: string; conversionFactor: string },
) {
  authorize(actor, "items:create")
  const factor = assertFactorString(input.conversionFactor, "faktor konversi")

  return db.transaction(async (tx: DbTx) => {
    const [it] = await tx.select().from(item).where(eq(item.id, input.itemId))
    if (!it) throw new NotFoundError("Barang tidak ditemukan.")
    if (it.baseUomId === input.uomId) {
      throw new ValidationError("Satuan dasar selalu memiliki faktor konversi 1.")
    }

    const id = `iu_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(itemUom)
      .values({
        id,
        itemId: input.itemId,
        uomId: input.uomId,
        conversionFactor: factor,
        isBase: false,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "item_uom.create",
      entity: "item_uom",
      entityId: id,
      after: created,
    })
    return created
  })
}

export async function addItemBarcode(
  actor: Actor,
  input: { itemId: string; uomId: string; barcode: string; isPrimary?: boolean },
) {
  authorize(actor, "items:create")
  const code = input.barcode.trim()
  if (!code) throw new ValidationError("Barcode wajib diisi.")

  return db.transaction(async (tx: DbTx) => {
    const id = `bc_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(itemBarcode)
      .values({
        id,
        itemId: input.itemId,
        uomId: input.uomId,
        barcode: code,
        isPrimary: input.isPrimary ?? false,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "item_barcode.create",
      entity: "item_barcode",
      entityId: id,
      after: created,
    })
    return created
  })
}

// ---- MD-06: Kontak ----
export async function listParties(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "contacts:view")
  return executor.select().from(party).orderBy(asc(party.code))
}

export async function createParty(
  actor: Actor,
  input: {
    code: string
    name: string
    type: "customer" | "supplier" | "both"
    npwp?: string | null
    nik?: string | null
    nitku?: string | null
    taxAddress?: string | null
    email?: string | null
    phone?: string | null
    paymentTermId?: string | null
    creditLimit?: string
    address?: string
    contactName?: string
  },
) {
  authorize(actor, "contacts:create")
  const code = input.code.trim().toUpperCase()
  if (!code || !input.name.trim()) {
    throw new ValidationError("Kode dan nama kontak wajib diisi.")
  }
  const creditLimit = input.creditLimit ? assertMoneyString(input.creditLimit, "limit kredit") : "0.00"

  return db.transaction(async (tx: DbTx) => {
    const id = `party_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(party)
      .values({
        id,
        code,
        name: input.name.trim(),
        type: input.type,
        npwp: input.npwp?.trim() || null,
        nik: input.nik?.trim() || null,
        nitku: input.nitku?.trim() || null,
        taxAddress: input.taxAddress?.trim() || null,
        email: input.email?.trim() || null,
        phone: input.phone?.trim() || null,
        paymentTermId: input.paymentTermId || null,
        creditLimit,
        active: true,
      })
      .returning()

    if (input.address?.trim()) {
      await tx.insert(partyAddress).values({
        id: `paddr_${crypto.randomUUID()}`,
        partyId: id,
        label: "Utama",
        address: input.address.trim(),
        isDefaultBilling: true,
        isDefaultShipping: true,
      })
    }
    if (input.contactName?.trim()) {
      await tx.insert(partyContact).values({
        id: `pc_${crypto.randomUUID()}`,
        partyId: id,
        name: input.contactName.trim(),
        phone: input.phone?.trim() || null,
        email: input.email?.trim() || null,
        isPrimary: true,
      })
    }

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "party.create",
      entity: "party",
      entityId: id,
      after: created,
    })
    return created
  })
}

// ---- MD-07: Termin Pembayaran ----
export async function listPaymentTerms(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "contacts:view")
  return executor.select().from(paymentTerm).orderBy(asc(paymentTerm.days))
}

// ---- MD-10: Kode Pajak & Tarif ----
export async function listTaxCodesWithRates(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "tax:view")
  const [codes, rates] = await Promise.all([
    executor.select().from(taxCode).orderBy(asc(taxCode.code)),
    executor.select().from(taxRate).orderBy(desc(taxRate.effectiveFrom)),
  ])
  return codes.map((c) => ({
    ...c,
    rates: rates.filter((r) => r.taxCodeId === c.id),
  }))
}

export async function addTaxRate(
  actor: Actor,
  input: {
    taxCodeId: string
    ratePercent: string
    dppNumerator: string
    dppDenominator: string
    effectiveFrom: string
    effectiveTo?: string | null
    legalBasis?: string | null
    note?: string | null
  },
) {
  authorize(actor, "tax:create")
  return db.transaction(async (tx: DbTx) => {
    const id = `tr_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(taxRate)
      .values({
        id,
        taxCodeId: input.taxCodeId,
        ratePercent: input.ratePercent,
        dppNumerator: input.dppNumerator,
        dppDenominator: input.dppDenominator,
        effectiveFrom: input.effectiveFrom,
        effectiveTo: input.effectiveTo || null,
        legalBasis: input.legalBasis || null,
        verified: false,
        note: input.note || "Ditambahkan manual — belum diverifikasi.",
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "tax_rate.create",
      entity: "tax_rate",
      entityId: id,
      after: created,
    })
    return created
  })
}

// ---- MD-11: Dimensi ----
export async function listDimensions(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "accounting:view")
  return executor.select().from(dimension).orderBy(asc(dimension.type), asc(dimension.code))
}

export async function createDimension(
  actor: Actor,
  input: { type: "department" | "project"; code: string; name: string },
) {
  authorize(actor, "accounting:create")
  const code = input.code.trim().toUpperCase()
  if (!code || !input.name.trim()) {
    throw new ValidationError("Kode dan nama dimensi wajib diisi.")
  }

  return db.transaction(async (tx: DbTx) => {
    const id = `dim_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(dimension)
      .values({ id, type: input.type, code, name: input.name.trim(), active: true })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "dimension.create",
      entity: "dimension",
      entityId: id,
      after: created,
    })
    return created
  })
}

// ---- DOC-01: Lampiran ----
function getStorageDir(): string {
  const configured = process.env.UPLOAD_DIR?.trim()
  const dir = configured
    ? path.resolve(/*turbopackIgnore: true*/ configured)
    : path.join(/*turbopackIgnore: true*/ process.cwd(), "storage", "attachments")
  fs.mkdirSync(dir, { recursive: true })
  return dir
}

const ALLOWED_MIME_PREFIXES = ["application/pdf", "image/png", "image/jpeg", "text/csv", "text/plain"]
const MAX_ATTACHMENT_BYTES = 10 * 1024 * 1024

export async function saveAttachment(
  actor: Actor,
  input: {
    entity: string
    entityId: string
    branchId?: string | null
    fileName: string
    mimeType: string
    buffer: Buffer
  },
) {
  authorize(actor, "documents:create", input.branchId ?? undefined)
  if (input.buffer.length === 0 || input.buffer.length > MAX_ATTACHMENT_BYTES) {
    throw new ValidationError("Ukuran lampiran harus antara 1 byte dan 10 MB.")
  }
  const okMime = ALLOWED_MIME_PREFIXES.some((p) => input.mimeType.startsWith(p))
  if (!okMime) {
    throw new ValidationError(`Tipe berkas ${input.mimeType} tidak diizinkan.`)
  }
  const safeName = path.basename(input.fileName).replace(/[^a-zA-Z0-9._-]/g, "_")
  const sha256 = crypto.createHash("sha256").update(input.buffer).digest("hex")
  const storageKey = `${crypto.randomUUID()}-${safeName}`
  fs.writeFileSync(path.join(getStorageDir(), storageKey), input.buffer)

  const id = `att_${crypto.randomUUID()}`
  const [created] = await db
    .insert(attachment)
    .values({
      id,
      entity: input.entity,
      entityId: input.entityId,
      branchId: input.branchId ?? null,
      fileName: safeName,
      storageKey,
      mimeType: input.mimeType,
      sizeBytes: String(input.buffer.length),
      sha256,
      uploadedBy: actor.id,
    })
    .returning()

  await writeAuditLog(db, {
    actorId: actor.id,
    actorEmail: actor.email,
    action: "attachment.upload",
    entity: "attachment",
    entityId: id,
    branchId: input.branchId ?? null,
    after: { entity: input.entity, entityId: input.entityId, fileName: safeName, sha256 },
  })
  return created
}

export async function listAttachments(
  actor: Actor,
  entity: string,
  entityId: string,
  branchId?: string | null,
) {
  authorize(actor, "documents:view", branchId ?? undefined)
  return db
    .select()
    .from(attachment)
    .where(and(eq(attachment.entity, entity), eq(attachment.entityId, entityId)))
    .orderBy(desc(attachment.createdAt))
}

export async function updateItemBaseUom(actor: Actor, itemId: string, newBaseUomId: string) {
  authorize(actor, "items:create")
  return db.transaction(async (tx: DbTx) => {
    const [existing] = await tx.select().from(item).where(eq(item.id, itemId))
    if (!existing) throw new NotFoundError("Barang tidak ditemukan.")
    if (existing.baseUomLocked) {
      throw new ConflictError("Satuan dasar sudah terkunci karena barang sudah memiliki transaksi stok.")
    }
    const [updated] = await tx
      .update(item)
      .set({ baseUomId: newBaseUomId, updatedAt: new Date() })
      .where(eq(item.id, itemId))
      .returning()
    return updated
  })
}
