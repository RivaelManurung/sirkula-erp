import { eq } from "drizzle-orm"
import { NextResponse } from "next/server"
import { db } from "@/db"
import { docRecord } from "@/db/schema"
import { authorize, getCurrentActor } from "@/domain/auth/authorize"
import { writeAuditLog } from "@/domain/shared/audit"
import { buildCsv } from "@/domain/shared/csv"
import { isAppError } from "@/domain/shared/errors"

export const dynamic = "force-dynamic"

export async function GET(
  _req: Request,
  context: { params: Promise<{ id: string }> },
) {
  try {
    const { id: branchId } = await context.params
    const actor = await getCurrentActor()
    authorize(actor, "documents:export", branchId)

    const rows = await db
      .select()
      .from(docRecord)
      .where(eq(docRecord.branchId, branchId))

    await writeAuditLog(db, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "export.branch_documents",
      entity: "branch",
      entityId: branchId,
      branchId,
      after: { rowCount: rows.length },
    })

    const csv = buildCsv(
      ["Nomor", "Jenis", "Status", "Tanggal", "Total", "Catatan"],
      rows.map((r) => [r.number ?? "(draft)", r.docType, r.status, r.docDate, r.totalAmount, r.notes ?? ""]),
    )

    return new NextResponse(csv, {
      status: 200,
      headers: {
        "Content-Type": "text/csv; charset=utf-8",
        "Content-Disposition": `attachment; filename="dokumen-${branchId}.csv"`,
        "Cache-Control": "no-store",
      },
    })
  } catch (err) {
    if (isAppError(err)) {
      return NextResponse.json({ error: err.message, code: err.code }, { status: err.status })
    }
    return NextResponse.json({ error: "Terjadi kesalahan server." }, { status: 500 })
  }
}
