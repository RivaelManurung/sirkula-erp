import { NextResponse, type NextRequest } from "next/server"
import { authorize, getCurrentActor } from "@/domain/auth/authorize"
import { getStockBalanceReport } from "@/domain/inventory/service"
import { buildCsv } from "@/domain/shared/csv"
import { buildExcelBuffer } from "@/domain/shared/excel"
import { isAppError } from "@/domain/shared/errors"
import { writeAuditLog } from "@/domain/shared/audit"
import { db } from "@/db"

/**
 * ADM-12 & RPT-04: Ekspor saldo & nilai stok (CSV/ExcelJS), aman dari formula injection.
 */
export async function GET(req: NextRequest) {
  try {
    const actor = await getCurrentActor()
    const branchId = req.nextUrl.searchParams.get("branchId") || undefined
    const warehouseId = req.nextUrl.searchParams.get("warehouseId") || undefined
    const format = (req.nextUrl.searchParams.get("format") || "csv").toLowerCase()

    authorize(actor, "inventory:export", branchId)

    const rows = await getStockBalanceReport(actor, { branchId, warehouseId })
    const headers = ["SKU", "Nama Barang", "Mode Lacak", "Kode Gudang", "Gudang", "Qty", "Rata-rata", "Nilai"]
    const data = rows.map((r) => [
      r.sku,
      r.itemName,
      r.trackingMode,
      r.warehouseCode,
      r.warehouseName,
      r.qty,
      r.avgCost,
      r.value,
    ])

    await writeAuditLog(db, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "inventory.export",
      entity: "stock_balance",
      branchId: branchId ?? null,
      after: { format, rows: rows.length },
    })

    if (format === "xlsx") {
      const buf = await buildExcelBuffer("Saldo Stok", headers, data)
      return new NextResponse(new Uint8Array(buf), {
        status: 200,
        headers: {
          "Content-Type": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
          "Content-Disposition": 'attachment; filename="saldo-stok.xlsx"',
          "Cache-Control": "no-store",
        },
      })
    }

    const csv = buildCsv(headers, data)
    return new NextResponse(csv, {
      status: 200,
      headers: {
        "Content-Type": "text/csv; charset=utf-8",
        "Content-Disposition": 'attachment; filename="saldo-stok.csv"',
        "Cache-Control": "no-store",
      },
    })
  } catch (err) {
    if (isAppError(err)) {
      return NextResponse.json({ error: err.message, code: err.code }, { status: err.status })
    }
    return NextResponse.json({ error: "Gagal mengekspor data stok." }, { status: 500 })
  }
}
