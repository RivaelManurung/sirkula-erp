import { NextResponse, type NextRequest } from "next/server"
import { authorize, getCurrentActor } from "@/domain/auth/authorize"
import { listAttachments, saveAttachment } from "@/domain/master/service"
import { isAppError } from "@/domain/shared/errors"

export async function GET(req: NextRequest) {
  try {
    const actor = await getCurrentActor()
    const entity = req.nextUrl.searchParams.get("entity") ?? ""
    const entityId = req.nextUrl.searchParams.get("entityId") ?? ""
    const branchId = req.nextUrl.searchParams.get("branchId") || undefined
    authorize(actor, "documents:view", branchId)
    const rows = await listAttachments(actor, entity, entityId, branchId)
    return NextResponse.json({ ok: true, rows })
  } catch (err) {
    if (isAppError(err)) {
      return NextResponse.json({ error: err.message, code: err.code }, { status: err.status })
    }
    return NextResponse.json({ error: "Gagal mengambil daftar lampiran." }, { status: 500 })
  }
}

export async function POST(req: NextRequest) {
  try {
    const actor = await getCurrentActor()
    const formData = await req.formData()
    const entity = String(formData.get("entity") ?? "")
    const entityId = String(formData.get("entityId") ?? "")
    const branchId = String(formData.get("branchId") ?? "") || undefined
    const file = formData.get("file")

    authorize(actor, "documents:create", branchId)
    if (!(file instanceof File) || !entity || !entityId) {
      return NextResponse.json({ error: "Data lampiran tidak lengkap." }, { status: 400 })
    }

    const buffer = Buffer.from(await file.arrayBuffer())
    const created = await saveAttachment(actor, {
      entity,
      entityId,
      branchId,
      fileName: file.name,
      mimeType: file.type || "application/octet-stream",
      buffer,
    })
    return NextResponse.json({ ok: true, data: created }, { status: 201 })
  } catch (err) {
    if (isAppError(err)) {
      return NextResponse.json({ error: err.message, code: err.code }, { status: err.status })
    }
    return NextResponse.json({ error: "Gagal mengunggah lampiran." }, { status: 500 })
  }
}
