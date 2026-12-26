"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { StatusBadge } from "@/components/erp-ui"
import { createBranchAction } from "@/app/actions/f0"

interface BranchRow {
  id: string
  code: string
  name: string
  address: string | null
  nitku: string | null
  docSeries: string
  active: boolean
}

export function BranchClient({ branches, canCreate }: { branches: BranchRow[]; canCreate: boolean }) {
  const [msg, setMsg] = useState<{ type: "ok" | "err"; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  async function onCreate(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setMsg(null)
    setBusy(true)
    const res = await createBranchAction(new FormData(e.currentTarget))
    setBusy(false)
    setMsg(res.ok ? { type: "ok", text: res.message ?? "Tersimpan." } : { type: "err", text: res.error })
    if (res.ok) e.currentTarget.reset()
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

      {canCreate && (
        <form onSubmit={onCreate} className="panel p-4 grid gap-3">
          <h2>Tambah Cabang</h2>
          <div className="grid grid-cols-1 md:grid-cols-5 gap-2">
            <Input name="code" placeholder="Kode (mis. BDG)" required />
            <Input name="name" placeholder="Nama Cabang" required />
            <Input name="docSeries" placeholder="Seri Dokumen" required />
            <Input name="nitku" placeholder="NITKU (22 digit)" />
            <Input name="address" placeholder="Alamat" />
          </div>
          <div>
            <Button type="submit" disabled={busy} className="primary-action h-8 text-xs">
              Tambah Cabang
            </Button>
          </div>
        </form>
      )}

      <div className="panel overflow-hidden">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kode</TableHead>
              <TableHead>Nama</TableHead>
              <TableHead>Seri</TableHead>
              <TableHead>NITKU</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Ekspor / Cetak</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {branches.map((b) => (
              <TableRow key={b.id}>
                <TableCell className="font-mono text-xs">{b.code}</TableCell>
                <TableCell className="text-xs font-medium">{b.name}</TableCell>
                <TableCell className="font-mono text-xs">{b.docSeries}</TableCell>
                <TableCell className="font-mono text-xs">{b.nitku ?? "—"}</TableCell>
                <TableCell><StatusBadge status={b.active ? "Aman" : "Ditinjau"} /></TableCell>
                <TableCell className="text-xs">
                  <div className="flex gap-2">
                    <a className="underline text-primary" href={`/api/branches/${b.id}/export`}>CSV</a>
                    <a className="underline text-primary" href={`/api/branches/${b.id}/pdf`} target="_blank" rel="noreferrer">Cetak</a>
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
