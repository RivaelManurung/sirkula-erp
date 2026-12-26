"use server"

import { revalidatePath } from "next/cache"
import { db } from "@/db"
import { authorize, getCurrentActor, requireActor } from "@/domain/auth/authorize"
import { revokeAllUserSessions } from "@/domain/auth/session-guard"
import { writeAuditLog } from "@/domain/shared/audit"
import { isAppError } from "@/domain/shared/errors"
import {
  createBranch,
  createUserAccount,
  updateBranch,
  updateCompanyProfile,
  updateUserAssignments,
} from "@/domain/system/admin-service"
import { createEncryptedBackup } from "@/domain/system/backup"
import {
  amendDocument,
  approveDocument,
  cancelDocument,
  createDraftDocument,
  postDocument,
  submitForApproval,
  updateDraftDocument,
} from "@/domain/system/document-engine"
import { enqueueJob, QUEUES, retryJob } from "@/domain/system/jobs"
import { updateDocCounterConfig } from "@/domain/system/numbering"
import { createPeriod, lockPeriod, reopenPeriod } from "@/domain/system/period"

export type ActionResult<T = unknown> =
  | { ok: true; data: T; message?: string }
  | { ok: false; error: string; code?: string }

async function wrap<T>(fn: () => Promise<ActionResult<T>>): Promise<ActionResult<T>> {
  try {
    return await fn()
  } catch (err) {
    if (isAppError(err)) {
      return { ok: false, error: err.message, code: err.code }
    }
    return { ok: false, error: err instanceof Error ? err.message : "Terjadi kesalahan." }
  }
}

export async function saveCompanyAction(formData: FormData): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:create")
    const updated = await updateCompanyProfile(actor, {
      name: String(formData.get("name") ?? ""),
      legalName: String(formData.get("legalName") ?? ""),
      npwp: String(formData.get("npwp") ?? ""),
      isPkp: formData.get("isPkp") === "on" || formData.get("isPkp") === "true",
      taxRegime: String(formData.get("taxRegime") ?? "umum"),
      address: String(formData.get("address") ?? ""),
      phone: String(formData.get("phone") ?? ""),
      email: String(formData.get("email") ?? ""),
      letterhead: String(formData.get("letterhead") ?? ""),
      fiscalYearStartMonth: Number(formData.get("fiscalYearStartMonth") ?? 1),
    })
    revalidatePath("/pengaturan/perusahaan")
    return { ok: true, data: updated, message: "Profil perusahaan tersimpan." }
  })
}

export async function createBranchAction(formData: FormData): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "branches:create")
    const created = await createBranch(actor, {
      code: String(formData.get("code") ?? ""),
      name: String(formData.get("name") ?? ""),
      address: String(formData.get("address") ?? ""),
      phone: String(formData.get("phone") ?? ""),
      nitku: String(formData.get("nitku") ?? ""),
      docSeries: String(formData.get("docSeries") ?? ""),
    })
    revalidatePath("/pengaturan/cabang")
    return { ok: true, data: created, message: `Cabang ${created.name} ditambahkan.` }
  })
}

export async function updateBranchAction(branchId: string, formData: FormData): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "branches:create")
    const updated = await updateBranch(actor, branchId, {
      name: String(formData.get("name") ?? ""),
      address: String(formData.get("address") ?? ""),
      phone: String(formData.get("phone") ?? ""),
      nitku: String(formData.get("nitku") ?? ""),
      docSeries: String(formData.get("docSeries") ?? ""),
      active: formData.get("active") === "true" || formData.get("active") === "on",
    })
    revalidatePath("/pengaturan/cabang")
    return { ok: true, data: updated, message: "Cabang diperbarui." }
  })
}

export async function createUserAction(formData: FormData): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:create")
    const roleIds = formData.getAll("roleIds").map(String)
    const branchIds = formData.getAll("branchIds").map(String)
    const res = await createUserAccount(actor, {
      name: String(formData.get("name") ?? ""),
      email: String(formData.get("email") ?? ""),
      password: String(formData.get("password") ?? ""),
      roleIds,
      branchIds,
      reason: String(formData.get("reason") ?? "Pembuatan akun baru"),
    })
    revalidatePath("/pengaturan/pengguna")
    const warningText =
      res.riskyWarnings.length > 0
        ? ` Peringatan pemisahan tugas: ${res.riskyWarnings.map((w) => w.label).join("; ")}.`
        : ""
    return { ok: true, data: res, message: `Pengguna berhasil dibuat.${warningText}` }
  })
}

export async function updateUserAssignmentsAction(
  targetUserId: string,
  formData: FormData,
): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:post")
    const res = await updateUserAssignments(actor, {
      targetUserId,
      roleIds: formData.getAll("roleIds").map(String),
      branchIds: formData.getAll("branchIds").map(String),
      active: formData.get("active") === "true" || formData.get("active") === "on",
      reason: String(formData.get("reason") ?? ""),
    })
    revalidatePath("/pengaturan/pengguna")
    const warningText =
      res.riskyWarnings.length > 0
        ? ` Peringatan: ${res.riskyWarnings.map((w) => w.label).join("; ")}.`
        : ""
    return { ok: true, data: res, message: `Hak akses pengguna diperbarui.${warningText}` }
  })
}

export async function revokeSessionsAction(targetUserId: string): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:cancel")
    const count = await revokeAllUserSessions(
      targetUserId,
      actor.id,
      actor.email,
      "Dicabut oleh admin dari layar Pengguna & Peran",
    )
    revalidatePath("/pengaturan/pengguna")
    return { ok: true, data: { count }, message: `${count} sesi pengguna dicabut.` }
  })
}

export async function createPeriodAction(formData: FormData): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "accounting:create")
    const created = await createPeriod(actor, {
      code: String(formData.get("code") ?? ""),
      name: String(formData.get("name") ?? ""),
      startDate: String(formData.get("startDate") ?? ""),
      endDate: String(formData.get("endDate") ?? ""),
    })
    revalidatePath("/keuangan/periode")
    return { ok: true, data: created, message: `Periode ${created.code} dibuat.` }
  })
}

export async function lockPeriodAction(periodId: string): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "accounting:post")
    const updated = await lockPeriod(actor, periodId, "Dikunci dari layar Periode")
    revalidatePath("/keuangan/periode")
    return { ok: true, data: updated, message: `Periode ${updated.code} dikunci.` }
  })
}

export async function reopenPeriodAction(periodId: string, reason: string): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "accounting:cancel")
    const updated = await reopenPeriod(actor, periodId, reason)
    revalidatePath("/keuangan/periode")
    return { ok: true, data: updated, message: `Periode ${updated.code} dibuka kembali.` }
  })
}

export async function saveDocCounterAction(formData: FormData): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:create")
    const docType = String(formData.get("docType") ?? "").trim().toUpperCase()
    const branchId = String(formData.get("branchId") ?? "")
    const period = String(formData.get("period") ?? "").trim()
    const prefix = String(formData.get("prefix") ?? "").trim().toUpperCase()
    const padding = Number(formData.get("padding") ?? 4)
    const format = String(formData.get("format") ?? "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}").trim()

    const result = await db.transaction(async (tx) => {
      const changed = await updateDocCounterConfig(tx, {
        docType,
        branchId,
        period,
        prefix,
        padding,
        format,
      })
      await writeAuditLog(tx, {
        actorId: actor.id,
        actorEmail: actor.email,
        action: "doc_counter.upsert",
        entity: "doc_counter",
        entityId: changed.after.id,
        branchId,
        before: changed.before,
        after: changed.after,
      })
      return changed.after
    })
    revalidatePath("/pengaturan/penomoran")
    return { ok: true, data: result, message: "Aturan penomoran tersimpan." }
  })
}

export async function triggerBackupAction(): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:post")
    const result = await createEncryptedBackup({ actor })
    revalidatePath("/pengaturan/sistem")
    return { ok: true, data: result, message: `Backup terenkripsi dibuat: ${result.fileName}` }
  })
}

export async function enqueueInvariantJobAction(): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:post")
    const job = await enqueueJob(actor, QUEUES.INVARIANT_CHECK, { source: "admin_ui" })
    revalidatePath("/pengaturan/sistem")
    return { ok: true, data: job, message: "Job pemeriksaan invariant dimasukkan ke antrean." }
  })
}

export async function retryJobAction(jobId: string): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    authorize(actor, "admin_settings:post")
    const job = await retryJob(actor, jobId)
    revalidatePath("/pengaturan/sistem")
    return { ok: true, data: job, message: "Job diantrekan ulang." }
  })
}

export async function createFoundationDocAction(formData: FormData): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await getCurrentActor()
    const branchId = String(formData.get("branchId") ?? "")
    authorize(actor, "documents:create", branchId)
    const created = await createDraftDocument(actor, {
      docType: String(formData.get("docType") ?? "DOC_TEST"),
      branchId,
      docDate: String(formData.get("docDate") ?? new Date().toISOString().slice(0, 10)),
      postingDate: String(formData.get("postingDate") ?? formData.get("docDate") ?? new Date().toISOString().slice(0, 10)),
      totalAmount: String(formData.get("totalAmount") ?? "0.00"),
      notes: String(formData.get("notes") ?? ""),
    })
    revalidatePath("/")
    revalidatePath("/dokumen")
    return { ok: true, data: created, message: "Draft dokumen dibuat." }
  })
}

export async function updateFoundationDocAction(
  docId: string,
  expectedVersion: number,
  formData: FormData,
): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await requireActor()
    const updated = await updateDraftDocument(actor, {
      docId,
      expectedVersion,
      totalAmount: String(formData.get("totalAmount") ?? "0.00"),
      notes: String(formData.get("notes") ?? ""),
    })
    revalidatePath("/dokumen")
    return { ok: true, data: updated, message: "Dokumen diperbarui." }
  })
}

export async function submitDocAction(docId: string, version: number): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await requireActor()
    const updated = await submitForApproval(actor, docId, version)
    revalidatePath("/dokumen")
    return { ok: true, data: updated, message: "Dokumen diajukan untuk persetujuan." }
  })
}

export async function approveDocAction(docId: string, version: number): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await requireActor()
    const updated = await approveDocument(actor, docId, version)
    revalidatePath("/dokumen")
    return { ok: true, data: updated, message: "Dokumen disetujui." }
  })
}

export async function postDocAction(
  docId: string,
  version: number,
  idempotencyKey: string,
): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await requireActor()
    const updated = await postDocument(actor, { docId, expectedVersion: version, idempotencyKey })
    revalidatePath("/dokumen")
    return { ok: true, data: updated, message: `Dokumen diposting: ${updated.number}` }
  })
}

export async function cancelDocAction(
  docId: string,
  version: number,
  reason: string,
  idempotencyKey: string,
): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await requireActor()
    const updated = await cancelDocument(actor, {
      docId,
      expectedVersion: version,
      reason,
      idempotencyKey,
    })
    revalidatePath("/dokumen")
    return { ok: true, data: updated, message: "Dokumen dibatalkan dengan baris pembalik." }
  })
}

export async function amendDocAction(docId: string): Promise<ActionResult> {
  return wrap(async () => {
    const actor = await requireActor()
    const amended = await amendDocument(actor, docId)
    revalidatePath("/dokumen")
    return { ok: true, data: amended, message: "Draft amend baru dibuat." }
  })
}
