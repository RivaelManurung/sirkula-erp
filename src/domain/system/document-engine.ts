import crypto from "node:crypto"
import { and, desc, eq, inArray, sql } from "drizzle-orm"
import { db, type DbExecutor, type DbTx } from "@/db"
import { docLedgerEvent, docRecord, idempotencyKey } from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { writeAuditLog } from "../shared/audit"
import {
  ConflictError,
  ForbiddenError,
  NotFoundError,
  ValidationError,
} from "../shared/errors"
import { assertMoneyString } from "../shared/money"
import { allocateDocumentNumber } from "./numbering"
import { assertPeriodOpen } from "./period"

export type DocStatus = "draft" | "pending_approval" | "approved" | "posted" | "cancelled"

function hashPayload(payload: unknown): string {
  return crypto.createHash("sha256").update(JSON.stringify(payload ?? {})).digest("hex")
}

async function acquireIdempotency<T>(
  tx: DbTx,
  key: string | undefined,
  scope: string,
  actorId: string,
  payload: unknown,
): Promise<{ replay: true; body: T } | { replay: false; key: string | null }> {
  if (!key) return { replay: false, key: null }
  const reqHash = hashPayload(payload)

  const inserted = await tx
    .insert(idempotencyKey)
    .values({
      key,
      scope,
      actorId,
      requestHash: reqHash,
      status: "processing",
    })
    .onConflictDoNothing({ target: idempotencyKey.key })
    .returning()

  if (inserted.length > 0) {
    return { replay: false, key }
  }

  const locked = await tx.execute(
    sql`SELECT key, scope, request_hash, status, response_body
        FROM idempotency_key
        WHERE key = ${key}
        FOR UPDATE`,
  )
  const existing = locked.rows[0] as
    | { key: string; scope: string; request_hash: string; status: string; response_body: T }
    | undefined

  if (!existing) return { replay: false, key }
  if (existing.request_hash !== reqHash) {
    throw new ConflictError(
      "Idempotency key sudah dipakai dengan isi permintaan berbeda.",
      "IDEMPOTENCY_MISMATCH",
    )
  }
  if (existing.status === "completed") {
    return { replay: true, body: existing.response_body }
  }
  throw new ConflictError("Permintaan dengan key ini sedang diproses.", "IDEMPOTENCY_IN_PROGRESS")
}

async function completeIdempotency(tx: DbTx, key: string | null, statusCode: number, body: unknown) {
  if (!key) return
  await tx
    .update(idempotencyKey)
    .set({
      status: "completed",
      responseCode: statusCode,
      responseBody: body,
    })
    .where(eq(idempotencyKey.key, key))
}

export async function listDocuments(actor: Actor, branchId?: string, executor: DbExecutor = db) {
  if (branchId) {
    authorize(actor, "documents:view", branchId)
    return executor
      .select()
      .from(docRecord)
      .where(eq(docRecord.branchId, branchId))
      .orderBy(desc(docRecord.createdAt))
  }
  authorize(actor, "documents:view")
  if (actor.branchIds.length === 0) return []
  return executor
    .select()
    .from(docRecord)
    .where(inArray(docRecord.branchId, actor.branchIds))
    .orderBy(desc(docRecord.createdAt))
}

export async function getDocumentById(actor: Actor, docId: string, executor: DbExecutor = db) {
  const [doc] = await executor.select().from(docRecord).where(eq(docRecord.id, docId))
  if (!doc) throw new NotFoundError("Dokumen tidak ditemukan.")
  authorize(actor, "documents:view", doc.branchId)
  return doc
}

export async function createDraftDocument(
  actor: Actor,
  input: {
    docType?: string
    branchId: string
    docDate: string
    postingDate?: string
    totalAmount: string
    notes?: string
    amendedFromId?: string | null
  },
) {
  authorize(actor, "documents:create", input.branchId)
  const amount = assertMoneyString(input.totalAmount, "total")

  return db.transaction(async (tx: DbTx) => {
    const id = `doc_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(docRecord)
      .values({
        id,
        docType: input.docType ?? "DOC_TEST",
        branchId: input.branchId,
        docDate: input.docDate,
        postingDate: input.postingDate ?? input.docDate,
        totalAmount: amount,
        notes: input.notes ?? null,
        amendedFromId: input.amendedFromId ?? null,
        status: "draft",
        version: 1,
        createdBy: actor.id,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "doc.create",
      entity: "doc_record",
      entityId: id,
      branchId: input.branchId,
      after: created,
    })
    return created
  })
}

export async function updateDraftDocument(
  actor: Actor,
  input: {
    docId: string
    expectedVersion: number
    totalAmount?: string
    notes?: string
    postingDate?: string
  },
) {
  return db.transaction(async (tx: DbTx) => {
    const locked = await tx.execute(sql`SELECT * FROM doc_record WHERE id = ${input.docId} FOR UPDATE`)
    const row = locked.rows[0] as Record<string, unknown> | undefined
    if (!row) throw new NotFoundError("Dokumen tidak ditemukan.")

    const branchId = String(row.branch_id)
    authorize(actor, "documents:create", branchId)

    const currentVersion = Number(row.version)
    if (currentVersion !== input.expectedVersion) {
      throw new ConflictError(
        "Dokumen sudah diubah pengguna lain. Muat ulang halaman.",
        "VERSION_CONFLICT",
        { expectedVersion: input.expectedVersion, currentVersion },
      )
    }

    const currentStatus = String(row.status) as DocStatus
    if (currentStatus === "posted" || currentStatus === "cancelled") {
      throw new ValidationError("Dokumen yang sudah diposting atau dibatalkan tidak bisa diubah.")
    }

    // PRD 4.1: Mengubah dokumen yang sedang/sudah disetujui membatalkan approval & kembali ke draft
    const nextStatus: DocStatus =
      currentStatus === "pending_approval" || currentStatus === "approved"
        ? "draft"
        : currentStatus

    const nextAmount =
      input.totalAmount !== undefined
        ? assertMoneyString(input.totalAmount, "total")
        : String(row.total_amount)

    const [updated] = await tx
      .update(docRecord)
      .set({
        totalAmount: nextAmount,
        notes: input.notes !== undefined ? input.notes : (row.notes as string | null),
        postingDate: input.postingDate ?? String(row.posting_date),
        status: nextStatus,
        approvedBy: nextStatus === "draft" ? null : (row.approved_by as string | null),
        approvedAt: nextStatus === "draft" ? null : (row.approved_at as Date | null),
        version: currentVersion + 1,
        updatedAt: new Date(),
      })
      .where(eq(docRecord.id, input.docId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: nextStatus !== currentStatus ? "doc.edit_reset_approval" : "doc.update",
      entity: "doc_record",
      entityId: input.docId,
      branchId,
      before: { status: currentStatus, version: currentVersion, totalAmount: row.total_amount },
      after: updated,
    })
    return updated
  })
}

export async function submitForApproval(actor: Actor, docId: string, expectedVersion: number) {
  return db.transaction(async (tx: DbTx) => {
    const locked = await tx.execute(sql`SELECT * FROM doc_record WHERE id = ${docId} FOR UPDATE`)
    const row = locked.rows[0] as Record<string, unknown> | undefined
    if (!row) throw new NotFoundError("Dokumen tidak ditemukan.")
    const branchId = String(row.branch_id)
    authorize(actor, "documents:create", branchId)

    if (Number(row.version) !== expectedVersion) {
      throw new ConflictError("Dokumen sudah diubah pengguna lain.", "VERSION_CONFLICT")
    }
    if (row.status !== "draft") {
      throw new ValidationError("Hanya dokumen draft yang bisa diajukan.")
    }

    const [updated] = await tx
      .update(docRecord)
      .set({ status: "pending_approval", version: expectedVersion + 1, updatedAt: new Date() })
      .where(eq(docRecord.id, docId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "doc.submit",
      entity: "doc_record",
      entityId: docId,
      branchId,
      before: { status: row.status },
      after: { status: "pending_approval", version: updated.version },
    })
    return updated
  })
}

export async function approveDocument(actor: Actor, docId: string, expectedVersion: number) {
  return db.transaction(async (tx: DbTx) => {
    const locked = await tx.execute(sql`SELECT * FROM doc_record WHERE id = ${docId} FOR UPDATE`)
    const row = locked.rows[0] as Record<string, unknown> | undefined
    if (!row) throw new NotFoundError("Dokumen tidak ditemukan.")
    const branchId = String(row.branch_id)
    authorize(actor, "documents:approve", branchId)

    if (Number(row.version) !== expectedVersion) {
      throw new ConflictError("Dokumen sudah diubah pengguna lain.", "VERSION_CONFLICT")
    }
    if (row.status !== "pending_approval") {
      throw new ValidationError("Hanya dokumen menunggu persetujuan yang bisa disetujui.")
    }
    // SoD: Pembuat tidak boleh menyetujui dokumennya sendiri
    if (String(row.created_by) === actor.id) {
      throw new ForbiddenError("Pembuat dokumen tidak boleh menyetujui dokumennya sendiri.")
    }

    const [updated] = await tx
      .update(docRecord)
      .set({
        status: "approved",
        approvedBy: actor.id,
        approvedAt: new Date(),
        version: expectedVersion + 1,
        updatedAt: new Date(),
      })
      .where(eq(docRecord.id, docId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "doc.approve",
      entity: "doc_record",
      entityId: docId,
      branchId,
      before: { status: row.status },
      after: { status: "approved", approvedBy: actor.id, version: updated.version },
    })
    return updated
  })
}

/**
 * ADM-07 & Section 8.2: Posting dalam 1 transaksi database, idempoten, optimistic lock, periode terbuka, penomoran akhir.
 */
export async function postDocument(
  actor: Actor,
  input: { docId: string; expectedVersion: number; idempotencyKey?: string },
) {
  return db.transaction(async (tx: DbTx) => {
    // 1. Cek idempotency key
    const idem = await acquireIdempotency<typeof docRecord.$inferSelect>(
      tx,
      input.idempotencyKey,
      "doc.post",
      actor.id,
      { docId: input.docId, expectedVersion: input.expectedVersion },
    )
    if (idem.replay) return idem.body

    // 2. Kunci dokumen & cek status + version
    const locked = await tx.execute(sql`SELECT * FROM doc_record WHERE id = ${input.docId} FOR UPDATE`)
    const row = locked.rows[0] as Record<string, unknown> | undefined
    if (!row) throw new NotFoundError("Dokumen tidak ditemukan.")

    const branchId = String(row.branch_id)
    // 3. Cek izin, cabang, dan periode
    authorize(actor, "documents:post", branchId)

    const currentVersion = Number(row.version)
    if (currentVersion !== input.expectedVersion) {
      throw new ConflictError(
        "Dokumen sudah diubah pengguna lain. Muat ulang halaman.",
        "VERSION_CONFLICT",
      )
    }

    const currentStatus = String(row.status) as DocStatus
    if (currentStatus !== "draft" && currentStatus !== "approved") {
      throw new ValidationError(
        `Dokumen dengan status "${currentStatus}" tidak dapat diposting.`,
      )
    }

    const postingDate =
      row.posting_date instanceof Date
        ? row.posting_date.toISOString().slice(0, 10)
        : String(row.posting_date).slice(0, 10)
    const period = await assertPeriodOpen(postingDate, tx)

    // 8. Ambil nomor resmi paling akhir di dalam transaksi
    const officialNumber = row.number
      ? String(row.number)
      : await allocateDocumentNumber(tx, {
          docType: String(row.doc_type),
          branchId,
          postingDate,
        })

    // 6. Tulis entri ledger append-only
    const totalAmount = String(row.total_amount)
    await tx.insert(docLedgerEvent).values({
      id: `dle_${crypto.randomUUID()}`,
      docId: input.docId,
      docType: String(row.doc_type),
      branchId,
      postingDate,
      periodId: period.id,
      purpose: "post",
      debit: totalAmount,
      credit: totalAmount,
      createdBy: actor.id,
    })

    // 7. Perbarui status dokumen
    const [updated] = await tx
      .update(docRecord)
      .set({
        number: officialNumber,
        periodId: period.id,
        status: "posted",
        postedBy: actor.id,
        postedAt: new Date(),
        version: currentVersion + 1,
        updatedAt: new Date(),
      })
      .where(eq(docRecord.id, input.docId))
      .returning()

    // 9. Audit log
    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "doc.post",
      entity: "doc_record",
      entityId: input.docId,
      branchId,
      before: { status: currentStatus, version: currentVersion },
      after: { status: "posted", number: officialNumber, periodId: period.id, version: updated.version },
    })

    await completeIdempotency(tx, idem.key, 200, updated)
    return updated
  })
}

export async function cancelDocument(
  actor: Actor,
  input: { docId: string; expectedVersion: number; reason: string; idempotencyKey?: string },
) {
  const trimmedReason = input.reason.trim()
  if (trimmedReason.length < 3) {
    throw new ValidationError("Alasan pembatalan wajib diisi.")
  }

  return db.transaction(async (tx: DbTx) => {
    const idem = await acquireIdempotency<typeof docRecord.$inferSelect>(
      tx,
      input.idempotencyKey,
      "doc.cancel",
      actor.id,
      { docId: input.docId, expectedVersion: input.expectedVersion, reason: trimmedReason },
    )
    if (idem.replay) return idem.body

    const locked = await tx.execute(sql`SELECT * FROM doc_record WHERE id = ${input.docId} FOR UPDATE`)
    const row = locked.rows[0] as Record<string, unknown> | undefined
    if (!row) throw new NotFoundError("Dokumen tidak ditemukan.")

    const branchId = String(row.branch_id)
    authorize(actor, "documents:cancel", branchId)

    const currentVersion = Number(row.version)
    if (currentVersion !== input.expectedVersion) {
      throw new ConflictError("Dokumen sudah diubah pengguna lain.", "VERSION_CONFLICT")
    }

    const currentStatus = String(row.status) as DocStatus
    if (currentStatus !== "posted") {
      throw new ValidationError("Hanya dokumen yang sudah diposting yang bisa dibatalkan.")
    }

    const postingDate =
      row.posting_date instanceof Date
        ? row.posting_date.toISOString().slice(0, 10)
        : String(row.posting_date).slice(0, 10)
    const period = await assertPeriodOpen(postingDate, tx)

    // Find original ledger event to reverse
    const [origEvent] = await tx
      .select()
      .from(docLedgerEvent)
      .where(and(eq(docLedgerEvent.docId, input.docId), eq(docLedgerEvent.purpose, "post")))

    if (origEvent) {
      await tx.insert(docLedgerEvent).values({
        id: `dle_${crypto.randomUUID()}`,
        docId: input.docId,
        docType: String(row.doc_type),
        branchId,
        postingDate,
        periodId: period.id,
        purpose: "reverse",
        debit: origEvent.credit,
        credit: origEvent.debit,
        reversesId: origEvent.id,
        createdBy: actor.id,
      })
    }

    const [updated] = await tx
      .update(docRecord)
      .set({
        status: "cancelled",
        cancelReason: trimmedReason,
        cancelledBy: actor.id,
        cancelledAt: new Date(),
        version: currentVersion + 1,
        updatedAt: new Date(),
      })
      .where(eq(docRecord.id, input.docId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "doc.cancel",
      entity: "doc_record",
      entityId: input.docId,
      branchId,
      before: { status: "posted", version: currentVersion },
      after: { status: "cancelled", cancelReason: trimmedReason, version: updated.version },
      reason: trimmedReason,
    })

    await completeIdempotency(tx, idem.key, 200, updated)
    return updated
  })
}

export async function amendDocument(actor: Actor, cancelledDocId: string) {
  return db.transaction(async (tx: DbTx) => {
    const [orig] = await tx.select().from(docRecord).where(eq(docRecord.id, cancelledDocId))
    if (!orig) throw new NotFoundError("Dokumen asal tidak ditemukan.")
    authorize(actor, "documents:create", orig.branchId)
    if (orig.status !== "cancelled") {
      throw new ValidationError("Hanya dokumen dibatalkan yang bisa di-amend.")
    }

    const id = `doc_${crypto.randomUUID()}`
    const [amended] = await tx
      .insert(docRecord)
      .values({
        id,
        docType: orig.docType,
        branchId: orig.branchId,
        docDate: orig.docDate,
        postingDate: orig.postingDate,
        totalAmount: orig.totalAmount,
        notes: orig.notes,
        amendedFromId: orig.id,
        status: "draft",
        version: 1,
        createdBy: actor.id,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "doc.amend",
      entity: "doc_record",
      entityId: id,
      branchId: orig.branchId,
      after: { amendedFromId: orig.id },
    })
    return amended
  })
}
