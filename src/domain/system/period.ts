import crypto from "node:crypto"
import { and, asc, eq, gte, lte } from "drizzle-orm"
import { db, type DbExecutor, type DbTx } from "@/db"
import { accountingPeriod } from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { writeAuditLog } from "../shared/audit"
import { NotFoundError, PeriodLockedError, ValidationError } from "../shared/errors"

export async function listPeriods(executor: DbExecutor = db) {
  return executor.select().from(accountingPeriod).orderBy(asc(accountingPeriod.startDate))
}

export async function findPeriodForDate(
  dateStr: string,
  executor: DbExecutor = db,
) {
  const [period] = await executor
    .select()
    .from(accountingPeriod)
    .where(and(lte(accountingPeriod.startDate, dateStr), gte(accountingPeriod.endDate, dateStr)))
  return period ?? null
}

/**
 * BR-09 & INV-T09: Tolak posting/batal bila tanggal berada di periode terkunci atau periode belum dibuat.
 */
export async function assertPeriodOpen(
  dateStr: string,
  executor: DbExecutor = db,
) {
  const period = await findPeriodForDate(dateStr, executor)
  if (!period) {
    throw new ValidationError(
      `Periode akuntansi untuk tanggal ${dateStr} belum tersedia. Buat periode terlebih dahulu.`,
    )
  }
  if (period.status !== "open") {
    throw new PeriodLockedError(period.code)
  }
  return period
}

export async function createPeriod(
  actor: Actor,
  input: { code: string; name: string; startDate: string; endDate: string },
) {
  authorize(actor, "accounting:create")
  if (!/^\d{4}-\d{2}$/.test(input.code)) {
    throw new ValidationError("Kode periode harus berformat YYYY-MM.")
  }
  if (input.endDate < input.startDate) {
    throw new ValidationError("Tanggal akhir tidak boleh sebelum tanggal mulai.")
  }

  return db.transaction(async (tx: DbTx) => {
    const id = `period_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(accountingPeriod)
      .values({
        id,
        code: input.code,
        name: input.name,
        startDate: input.startDate,
        endDate: input.endDate,
        status: "open",
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "period.create",
      entity: "accounting_period",
      entityId: id,
      after: created,
    })
    return created
  })
}

export async function lockPeriod(actor: Actor, periodId: string, reason?: string) {
  authorize(actor, "accounting:post")

  return db.transaction(async (tx: DbTx) => {
    const [existing] = await tx
      .select()
      .from(accountingPeriod)
      .where(eq(accountingPeriod.id, periodId))
    if (!existing) throw new NotFoundError("Periode akuntansi tidak ditemukan.")
    if (existing.status === "locked") return existing

    const [updated] = await tx
      .update(accountingPeriod)
      .set({
        status: "locked",
        lockedAt: new Date(),
        lockedBy: actor.id,
        updatedAt: new Date(),
      })
      .where(eq(accountingPeriod.id, periodId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "period.lock",
      entity: "accounting_period",
      entityId: periodId,
      before: existing,
      after: updated,
      reason: reason ?? "Kunci periode akuntansi",
    })
    return updated
  })
}

export async function reopenPeriod(actor: Actor, periodId: string, reason: string) {
  authorize(actor, "accounting:cancel")
  const trimmedReason = reason.trim()
  if (trimmedReason.length < 5) {
    throw new ValidationError("Alasan membuka kembali periode wajib diisi (min. 5 karakter).")
  }

  return db.transaction(async (tx: DbTx) => {
    const [existing] = await tx
      .select()
      .from(accountingPeriod)
      .where(eq(accountingPeriod.id, periodId))
    if (!existing) throw new NotFoundError("Periode akuntansi tidak ditemukan.")
    if (existing.status === "open") return existing

    const [updated] = await tx
      .update(accountingPeriod)
      .set({
        status: "open",
        reopenedAt: new Date(),
        reopenedBy: actor.id,
        reopenReason: trimmedReason,
        updatedAt: new Date(),
      })
      .where(eq(accountingPeriod.id, periodId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "period.reopen",
      entity: "accounting_period",
      entityId: periodId,
      before: existing,
      after: updated,
      reason: trimmedReason,
    })
    return updated
  })
}
