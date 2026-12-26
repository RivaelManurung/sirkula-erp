import { NextResponse, type NextRequest } from "next/server"
import { authorize, getCurrentActor } from "@/domain/auth/authorize"
import { previewOpeningStockImport } from "@/domain/system/import-service"
import { isAppError } from "@/domain/shared/errors"

/**
 * ADM-11 & AC-16: Unggah CSV/XLSX saldo awal stok untuk pratinjau validasi.
 */
export async function POST(req: NextRequest) {
  try {
    const actor = await getCurrentActor()
    const formData = await req.formData()
    const branchId = String(formData.get("branchId") ?? "")
    const file = formData.get("file")

    authorize(actor, "inventory:create", branchId || undefined)

    if (!(file instanceof File)) {
      return NextResponse.json({ error: "Berkas CSV atau XLSX wajib diunggah." }, { status: 400 })
    }

    const buffer = Buffer.from(await file.arrayBuffer())
    const batch = await previewOpeningStockImport(actor, {
      branchId,
      fileName: file.name,
      buffer,
    })

    return NextResponse.json({ ok: true, batch }, { status: 200 })
  } catch (err) {
    if (isAppError(err)) {
      return NextResponse.json({ error: err.message, code: err.code }, { status: err.status })
    }
    return NextResponse.json({ error: "Gagal memproses berkas impor." }, { status: 500 })
  }
}
