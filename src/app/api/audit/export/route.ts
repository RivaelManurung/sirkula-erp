import { desc } from "drizzle-orm"
import { NextResponse } from "next/server"
import { db } from "@/db"
import { auditLog } from "@/db/schema"
import { authorize, getCurrentActor } from "@/domain/auth/authorize"
import { writeAuditLog } from "@/domain/shared/audit"
import { buildCsv } from "@/domain/shared/csv"
import { isAppError } from "@/domain/shared/errors"

export const dynamic = "force-dynamic"

export async function GET() {
  try {
    const actor = await getCurrentActor()
    authorize(actor, "audit_log:export")

    const rows = await db
      .select()
      .from(auditLog)
      .orderBy(desc(auditLog.at))
      .limit(2000)

    await writeAuditLog(db, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "export.audit_log",
      entity: "audit_log",
      after: { rowCount: rows.length },
    })

    const csv = buildCsv(
      ["Waktu", "Aktor", "Aksi", "Entitas", "ID Entitas", "Cabang", "Alasan", "IP"],
      rows.map((r) => [
        r.at.toISOString(),
        r.actorEmail ?? r.actorId ?? "",
        r.action,
        r.entity,
        r.entityId ?? "",
        r.branchId ?? "",
        r.reason ?? "",
        r.ip ?? "",
      ]),
    )

    return new NextResponse(csv, {
      status: 200,
      headers: {
        "Content-Type": "text/csv; charset=utf-8",
        "Content-Disposition": 'attachment; filename="audit-log.csv"',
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
