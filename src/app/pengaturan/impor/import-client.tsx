"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import { commitImportBatchAction } from "@/app/actions/f1"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export function ImportClient({
  batches,
  branches,
}: {
  batches: Array<{
    id: string
    fileName: string
    status: string
    totalRows: number
    validRows: number
    errorRows: number
    createdDocId: string | null
  }>
  branches: Array<{ id: string; code: string; name: string }>
}) {
  const router = useRouter()
  const [branchId, setBranchId] = useState(branches[0]?.id ?? "")
  const [file, setFile] = useState<File | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [msg, setMsg] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  async function onUpload(e: React.FormEvent) {
    e.preventDefault()
    if (!file) return
    setError(null)
    setMsg(null)
    setBusy(true)
    const fd = new FormData()
    fd.append("branchId", branchId)
    fd.append("file", file)
    const res = await fetch("/api/inventory/import", { method: "POST", body: fd })
    const json = await res.json()
    setBusy(false)
    if (!res.ok) {
      setError(json.error || "Gagal memproses berkas.")
      return
    }
    setMsg(`Pratinjau selesai: ${json.batch.validRows} valid, ${json.batch.errorRows} error.`)
    setFile(null)
    router.refresh()
  }

  async function onCommit(id: string) {
    setError(null)
    const res = await commitImportBatchAction(id)
    if (!res.ok) {
      setError(res.error)
      return
    }
    setMsg("Draft dokumen saldo awal berhasil dibuat dari impor.")
    router.refresh()
  }

  return (
    <div className="space-y-4">
      <form onSubmit={onUpload} className="panel p-4 flex flex-wrap gap-3 items-end">
        <div className="space-y-1">
          <label className="text-xs font-medium">Cabang</label>
          <select className="form-select" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
            {branches.map((b) => <option key={b.id} value={b.id}>{b.code} — {b.name}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Berkas CSV / XLSX</label>
          <input
            type="file"
            accept=".csv,.xlsx"
            onChange={(e) => setFile(e.target.files?.[0] ?? null)}
            className="text-xs"
            required
          />
        </div>
        <Button type="submit" disabled={busy}>{busy ? "Memvalidasi..." : "Unggah & Pratinjau"}</Button>
        <div className="w-full text-xs text-muted-foreground">
          Kolom wajib: <code>sku, warehouse_code, uom_code, qty, unit_cost, posting_date</code> (opsional: <code>batch_code, expiry_date</code>).
        </div>
        {error && <p className="w-full text-xs text-destructive">{error}</p>}
        {msg && <p className="w-full text-xs text-emerald-700">{msg}</p>}
      </form>

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Berkas</TableHead>
              <TableHead>Total</TableHead>
              <TableHead>Valid</TableHead>
              <TableHead>Error</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {batches.map((b) => (
              <TableRow key={b.id}>
                <TableCell className="font-medium">{b.fileName}</TableCell>
                <TableCell className="tabular">{b.totalRows}</TableCell>
                <TableCell className="tabular">{b.validRows}</TableCell>
                <TableCell className="tabular">{b.errorRows}</TableCell>
                <TableCell><Badge variant="outline">{b.status}</Badge></TableCell>
                <TableCell>
                  {b.status === "previewed" && b.errorRows === 0 && (
                    <Button size="sm" variant="outline" onClick={() => onCommit(b.id)}>Commit Draft</Button>
                  )}
                  {b.createdDocId && <span className="text-xs text-muted-foreground">Draft dibuat</span>}
                </TableCell>
              </TableRow>
            ))}
            {batches.length === 0 && (
              <TableRow><TableCell colSpan={6} className="text-muted-foreground">Belum ada riwayat impor.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
