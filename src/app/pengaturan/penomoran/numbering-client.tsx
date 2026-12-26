"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { saveDocCounterAction } from "@/app/actions/f0"

export function NumberingClient({
  counters,
  branches,
  canEdit,
}: {
  counters: Array<{
    id: string
    docType: string
    branchId: string
    period: string
    prefix: string
    nextSeq: number
    padding: number
    format: string
  }>
  branches: Array<{ id: string; code: string; name: string }>
  canEdit: boolean
}) {
  const [msg, setMsg] = useState<{ type: "ok" | "err"; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  async function onSubmit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setMsg(null)
    setBusy(true)
    const res = await saveDocCounterAction(new FormData(e.currentTarget))
    setBusy(false)
    setMsg(res.ok ? { type: "ok", text: res.message ?? "Tersimpan." } : { type: "err", text: res.error })
  }

  return (
    <div className="grid gap-4">
      {msg && (
        <div
          role={msg.type === "err" ? "alert" : "status"}
          className={`rounded-md border px-3 py-2 text-xs ${
            msg.type === "ok"
              ? "border-emerald-200 bg-emerald-50 text-emerald-800"
              : "border-red-200 bg-red-50 text-red-700"
          }`}
        >
          {msg.text}
        </div>
      )}

      {canEdit && (
        <form onSubmit={onSubmit} className="panel p-4 grid gap-3">
          <h2>Atur Seri Penomoran</h2>
          <div className="grid grid-cols-1 md:grid-cols-6 gap-2">
            <Input name="docType" defaultValue="SALES_ORDER" placeholder="Jenis Dok" required />
            <select
              name="branchId"
              defaultValue={branches[0]?.id}
              className="h-9 rounded-md border border-input bg-white px-2 text-xs"
            >
              {branches.map((b) => (
                <option key={b.id} value={b.id}>{b.code}</option>
              ))}
            </select>
            <Input name="period" defaultValue="202612" placeholder="YYYYMM" required />
            <Input name="prefix" defaultValue="SO" placeholder="Prefix" required />
            <Input name="padding" type="number" defaultValue={4} min={2} max={8} required />
            <Input name="format" defaultValue="{PREFIX}-{SERIES}-{PERIOD}-{SEQ}" required />
          </div>
          <div>
            <Button type="submit" disabled={busy} className="primary-action h-8 text-xs">
              Simpan Aturan
            </Button>
          </div>
        </form>
      )}

      <div className="panel overflow-hidden">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Jenis</TableHead>
              <TableHead>Cabang</TableHead>
              <TableHead>Periode</TableHead>
              <TableHead>Prefix</TableHead>
              <TableHead>Berikutnya</TableHead>
              <TableHead>Format</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {counters.map((c) => (
              <TableRow key={c.id}>
                <TableCell className="font-mono text-xs">{c.docType}</TableCell>
                <TableCell className="text-xs">
                  {branches.find((b) => b.id === c.branchId)?.code ?? c.branchId}
                </TableCell>
                <TableCell className="font-mono text-xs">{c.period}</TableCell>
                <TableCell className="font-mono text-xs">{c.prefix}</TableCell>
                <TableCell className="text-xs tabular">{String(c.nextSeq).padStart(c.padding, "0")}</TableCell>
                <TableCell className="font-mono text-xs">{c.format}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
