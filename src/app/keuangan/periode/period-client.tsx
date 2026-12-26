"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { StatusBadge } from "@/components/erp-ui"
import { createPeriodAction, lockPeriodAction, reopenPeriodAction } from "@/app/actions/f0"

interface PeriodRow {
  id: string
  code: string
  name: string
  startDate: string
  endDate: string
  status: string
  reopenReason: string | null
}

export function PeriodClient({
  periods,
  canCreate,
  canLock,
  canReopen,
}: {
  periods: PeriodRow[]
  canCreate: boolean
  canLock: boolean
  canReopen: boolean
}) {
  const [msg, setMsg] = useState<{ type: "ok" | "err"; text: string } | null>(null)
  const [busy, setBusy] = useState<string | null>(null)

  async function onCreate(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setMsg(null)
    setBusy("create")
    const res = await createPeriodAction(new FormData(e.currentTarget))
    setBusy(null)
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
          <h2>Tambah Periode Akuntansi</h2>
          <div className="grid grid-cols-1 md:grid-cols-4 gap-2">
            <Input name="code" placeholder="YYYY-MM (mis. 2027-02)" required />
            <Input name="name" placeholder="Nama (mis. Februari 2027)" required />
            <Input name="startDate" type="date" required />
            <Input name="endDate" type="date" required />
          </div>
          <div>
            <Button type="submit" disabled={busy === "create"} className="primary-action h-8 text-xs">
              Tambah Periode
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
              <TableHead>Mulai</TableHead>
              <TableHead>Selesai</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Alasan Buka Kembali</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {periods.map((p) => (
              <TableRow key={p.id}>
                <TableCell className="font-mono text-xs">{p.code}</TableCell>
                <TableCell className="text-xs">{p.name}</TableCell>
                <TableCell className="text-xs tabular">{p.startDate}</TableCell>
                <TableCell className="text-xs tabular">{p.endDate}</TableCell>
                <TableCell>
                  <StatusBadge status={p.status === "open" ? "Aman" : "Ditinjau"} />
                  <span className="ml-2 text-xs">{p.status === "open" ? "Terbuka" : "Terkunci"}</span>
                </TableCell>
                <TableCell className="text-xs text-muted-foreground">{p.reopenReason ?? "—"}</TableCell>
                <TableCell>
                  {p.status === "open" && canLock && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={busy === p.id}
                      onClick={async () => {
                        setBusy(p.id)
                        const res = await lockPeriodAction(p.id)
                        setBusy(null)
                        setMsg(res.ok ? { type: "ok", text: res.message ?? "Dikunci." } : { type: "err", text: res.error })
                      }}
                    >
                      Kunci
                    </Button>
                  )}
                  {p.status === "locked" && canReopen && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={busy === p.id}
                      onClick={async () => {
                        const reason = window.prompt("Alasan membuka kembali periode (wajib):")
                        if (!reason) return
                        setBusy(p.id)
                        const res = await reopenPeriodAction(p.id, reason)
                        setBusy(null)
                        setMsg(res.ok ? { type: "ok", text: res.message ?? "Dibuka." } : { type: "err", text: res.error })
                      }}
                    >
                      Buka Kembali
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
