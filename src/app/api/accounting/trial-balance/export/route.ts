import { NextResponse, type NextRequest } from "next/server"
import { authorize, getCurrentActor } from "@/domain/auth/authorize"
import { getTrialBalance } from "@/domain/accounting/service"
import { buildCsv } from "@/domain/shared/csv"
import { buildExcelBuffer } from "@/domain/shared/excel"
import { isAppError } from "@/domain/shared/errors"
import { writeAuditLog } from "@/domain/shared/audit"
import { db } from "@/db"

/**
 * ADM-12 & FIN-03: Ekspor Neraca Saldo (CSV/ExcelJS).
 */
export async function GET(req: NextRequest) {
  try {
    const actor = await getCurrentActor()
    const branchId = req.nextUrl.searchParams.get("branchId") || undefined
    const asOfDate =
      req.nextUrl.searchParams.get("asOfDate") || new Date().toISOString().slice(0, 10)
    const format = (req.nextUrl.searchParams.get("format") || "csv").toLowerCase()

    authorize(actor, "accounting:export", branchId)

    const tb = await getTrialBalance(actor, { asOfDate, branchId })
    const headers = ["Kode Akun", "Nama Akun", "Tipe", "Debit", "Kredit", "Saldo"]
    const data = tb.rows.map((r) => [r.code, r.name, r.type, r.debit, r.credit, r.balance])

    await writeAuditLog(db, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "trial_balance.export",
      entity: "journal_entry",
      branchId: branchId ?? null,
      after: { asOfDate, format, rows: tb.rows.length },
    })

    if (format === "xlsx") {
      const buf = await buildExcelBuffer("Neraca Saldo", headers, data)
      return new NextResponse(new Uint8Array(buf), {
        status: 200,
        headers: {
          "Content-Type": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
          "Content-Disposition": `attachment; filename="neraca-saldo-${asOfDate}.xlsx"`,
          "Cache-Control": "no-store",
        },
      })
    }

    const csv = buildCsv(headers, data)
    return new NextResponse(csv, {
      status: 200,
      headers: {
        "Content-Type": "text/csv; charset=utf-8",
        "Content-Disposition": `attachment; filename="neraca-saldo-${asOfDate}.csv"`,
        "Cache-Control": "no-store",
      },
    })
  } catch (err) {
    if (isAppError(err)) {
      return NextResponse.json({ error: err.message, code: err.code }, { status: err.status })
    }
    return NextResponse.json({ error: "Gagal mengekspor neraca saldo." }, { status: 500 })
  }
}
