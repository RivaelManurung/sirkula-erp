import { eq } from "drizzle-orm"
import { NextResponse } from "next/server"
import { db } from "@/db"
import { branch, docRecord } from "@/db/schema"
import { authorize, getCurrentActor } from "@/domain/auth/authorize"
import { isAppError } from "@/domain/shared/errors"

export const dynamic = "force-dynamic"

function esc(value: string | null | undefined): string {
  return String(value ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;")
}

export async function GET(
  _req: Request,
  context: { params: Promise<{ id: string }> },
) {
  try {
    const { id: branchId } = await context.params
    const actor = await getCurrentActor()
    authorize(actor, "documents:view", branchId)

    const [br] = await db.select().from(branch).where(eq(branch.id, branchId))
    const rows = await db.select().from(docRecord).where(eq(docRecord.branchId, branchId))

    const html = `<!doctype html>
<html lang="id">
<head><meta charset="utf-8"><title>Cetak Cabang ${esc(br?.name ?? branchId)}</title>
<style>body{font-family:Inter,Arial,sans-serif;padding:24px;font-size:12px}table{width:100%;border-collapse:collapse;margin-top:16px}th,td{border:1px solid #ddd;padding:6px 8px;text-align:left}</style>
</head>
<body>
<h1>Laporan Dokumen Cabang — ${esc(br?.name ?? branchId)}</h1>
<p>Seri dokumen: ${esc(br?.docSeries)} · NITKU: ${esc(br?.nitku)}</p>
<table><thead><tr><th>Nomor</th><th>Jenis</th><th>Status</th><th>Tanggal</th><th>Total</th></tr></thead>
<tbody>${rows.map((r) => `<tr><td>${esc(r.number ?? "(draft)")}</td><td>${esc(r.docType)}</td><td>${esc(r.status)}</td><td>${esc(r.docDate)}</td><td>${esc(r.totalAmount)}</td></tr>`).join("")}</tbody>
</table>
</body></html>`

    return new NextResponse(html, {
      status: 200,
      headers: {
        "Content-Type": "text/html; charset=utf-8",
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
