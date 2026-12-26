"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { StatusBadge } from "@/components/erp-ui"
import {
  amendDocAction,
  approveDocAction,
  cancelDocAction,
  createFoundationDocAction,
  postDocAction,
  submitDocAction,
} from "@/app/actions/f0"

interface DocRow {
  id: string
  docType: string
  number: string | null
  branchId: string
  docDate: string
  postingDate: string
  status: string
  version: number
  totalAmount: string
  notes: string | null
  createdBy: string
}

export function DocClient({
  docs,
  branches,
  currentUserId,
  canCreate,
  canApprove,
  canPost,
  canCancel,
}: {
  docs: DocRow[]
  branches: Array<{ id: string; code: string; name: string }>
  currentUserId: string
  canCreate: boolean
  canApprove: boolean
  canPost: boolean
  canCancel: boolean
}) {
  const [msg, setMsg] = useState<{ type: "ok" | "err"; text: string } | null>(null)
  const [busy, setBusy] = useState<string | null>(null)

  const branchName = (id: string) => branches.find((b) => b.id === id)?.name ?? id

  async function handleCreate(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setMsg(null)
    setBusy("create")
    const fd = new FormData(e.currentTarget)
    const res = await createFoundationDocAction(fd)
    setBusy(null)
    setMsg(res.ok ? { type: "ok", text: res.message ?? "Tersimpan." } : { type: "err", text: res.error })
    if (res.ok) e.currentTarget.reset()
  }

  async function runAction(id: string, fn: () => Promise<{ ok: boolean; message?: string; error?: string }>) {
    setMsg(null)
    setBusy(id)
    const res = await fn()
    setBusy(null)
    setMsg(res.ok ? { type: "ok", text: res.message ?? "Selesai." } : { type: "err", text: res.error ?? "Gagal." })
  }

  const today = new Date().toISOString().slice(0, 10)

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

      {canCreate && branches.length > 0 && (
        <form onSubmit={handleCreate} className="panel p-4 grid gap-3">
          <h2>Buat Draft Dokumen Fondasi</h2>
          <div className="grid grid-cols-1 md:grid-cols-5 gap-2">
            <select
              name="branchId"
              defaultValue={branches[0]?.id}
              className="h-9 rounded-md border border-input bg-white px-2 text-xs"
            >
              {branches.map((b) => (
                <option key={b.id} value={b.id}>{b.code} — {b.name}</option>
              ))}
            </select>
            <Input name="docType" defaultValue="DOC_TEST" placeholder="Jenis" required />
            <Input name="docDate" type="date" defaultValue={today} required />
            <Input name="totalAmount" defaultValue="100000.00" placeholder="Nominal (mis. 100000.00)" required />
            <Input name="notes" placeholder="Catatan" />
          </div>
          <div>
            <Button type="submit" disabled={busy === "create"} className="primary-action h-8 text-xs">
              {busy === "create" ? "Menyimpan…" : "Simpan Draft"}
            </Button>
          </div>
        </form>
      )}

      <div className="panel overflow-hidden">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Nomor</TableHead>
              <TableHead>Cabang</TableHead>
              <TableHead>Tanggal</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Ver</TableHead>
              <TableHead className="text-right">Total</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {docs.map((doc) => (
              <TableRow key={doc.id}>
                <TableCell className="font-mono text-xs">{doc.number ?? "(draft)"}</TableCell>
                <TableCell className="text-xs">{branchName(doc.branchId)}</TableCell>
                <TableCell className="text-xs tabular">{doc.postingDate}</TableCell>
                <TableCell><StatusBadge status={doc.status} /></TableCell>
                <TableCell className="text-xs tabular">v{doc.version}</TableCell>
                <TableCell className="amount-cell text-xs">{doc.totalAmount}</TableCell>
                <TableCell>
                  <div className="flex flex-wrap gap-1">
                    {doc.status === "draft" && canCreate && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={busy === doc.id}
                        onClick={() => runAction(doc.id, () => submitDocAction(doc.id, doc.version))}
                      >
                        Ajukan
                      </Button>
                    )}
                    {doc.status === "pending_approval" && canApprove && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={busy === doc.id || doc.createdBy === currentUserId}
                        title={doc.createdBy === currentUserId ? "Pembuat tidak boleh menyetujui sendiri" : ""}
                        onClick={() => runAction(doc.id, () => approveDocAction(doc.id, doc.version))}
                      >
                        Setujui
                      </Button>
                    )}
                    {(doc.status === "draft" || doc.status === "approved") && canPost && (
                      <Button
                        size="sm"
                        className="primary-action"
                        disabled={busy === doc.id}
                        onClick={() =>
                          runAction(doc.id, () =>
                            postDocAction(doc.id, doc.version, `ui-post-${doc.id}-v${doc.version}`),
                          )
                        }
                      >
                        Posting
                      </Button>
                    )}
                    {doc.status === "posted" && canCancel && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={busy === doc.id}
                        onClick={() => {
                          const reason = window.prompt("Alasan pembatalan:")
                          if (!reason) return
                          runAction(doc.id, () =>
                            cancelDocAction(doc.id, doc.version, reason, `ui-cancel-${doc.id}-v${doc.version}`),
                          )
                        }}
                      >
                        Batalkan
                      </Button>
                    )}
                    {doc.status === "cancelled" && canCreate && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={busy === doc.id}
                        onClick={() => runAction(doc.id, () => amendDocAction(doc.id))}
                      >
                        Amend
                      </Button>
                    )}
                  </div>
                </TableCell>
              </TableRow>
            ))}
            {docs.length === 0 && (
              <TableRow>
                <TableCell colSpan={7} className="text-center text-xs text-muted-foreground py-6">
                  Belum ada dokumen fondasi.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
