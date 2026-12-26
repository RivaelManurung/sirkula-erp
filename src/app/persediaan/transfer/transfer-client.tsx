"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import { createStockTransferAction, dispatchStockTransferAction } from "@/app/actions/f1"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export function TransferClient({
  transfers,
  items,
  uoms,
  warehouses,
  branches,
}: {
  transfers: Array<{
    id: string
    number: string | null
    docDate: string
    fromWarehouseId: string
    toWarehouseId: string
    status: string
    notes: string | null
  }>
  items: Array<{ id: string; sku: string; name: string }>
  uoms: Array<{ id: string; code: string }>
  warehouses: Array<{ id: string; code: string; name: string; branchId: string; type: string }>
  branches: Array<{ id: string; code: string }>
}) {
  const router = useRouter()
  const [branchId, setBranchId] = useState(branches[0]?.id ?? "")
  const branchWhs = warehouses.filter((w) => w.branchId === branchId)
  const [fromWh, setFromWh] = useState(branchWhs.find((w) => w.type === "biasa")?.id ?? "")
  const [transitWh, setTransitWh] = useState(branchWhs.find((w) => w.type === "transit")?.id ?? "")
  const [toWh, setToWh] = useState(branchWhs.filter((w) => w.type === "biasa")[1]?.id ?? branchWhs[0]?.id ?? "")
  const [docDate, setDocDate] = useState("2026-12-26")
  const [itemId, setItemId] = useState(items[0]?.id ?? "")
  const [uomId, setUomId] = useState(uoms[0]?.id ?? "uom-pcs")
  const [qty, setQty] = useState("1")
  const [notes, setNotes] = useState("")
  const [error, setError] = useState<string | null>(null)

  async function onCreate(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    const res = await createStockTransferAction({
      branchId,
      fromWarehouseId: fromWh,
      transitWarehouseId: transitWh,
      toWarehouseId: toWh,
      docDate,
      notes,
      lines: [{ itemId, uomId, qty }],
    })
    if (!res.ok) {
      setError(res.error)
      return
    }
    setNotes("")
    router.refresh()
  }

  async function onDispatch(id: string) {
    setError(null)
    const res = await dispatchStockTransferAction(id, docDate, `disp-${id}`)
    if (!res.ok) {
      setError(res.error)
      return
    }
    router.refresh()
  }

  return (
    <div className="space-y-4">
      <form onSubmit={onCreate} className="panel p-4 grid grid-cols-1 md:grid-cols-4 gap-3 items-end">
        <div className="space-y-1">
          <label className="text-xs font-medium">Cabang</label>
          <select className="form-select w-full" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
            {branches.map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Gudang Asal</label>
          <select className="form-select w-full" value={fromWh} onChange={(e) => setFromWh(e.target.value)}>
            {branchWhs.map((w) => <option key={w.id} value={w.id}>{w.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Gudang Transit</label>
          <select className="form-select w-full" value={transitWh} onChange={(e) => setTransitWh(e.target.value)}>
            {branchWhs.map((w) => <option key={w.id} value={w.id}>{w.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Gudang Tujuan</label>
          <select className="form-select w-full" value={toWh} onChange={(e) => setToWh(e.target.value)}>
            {branchWhs.map((w) => <option key={w.id} value={w.id}>{w.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Barang</label>
          <select className="form-select w-full" value={itemId} onChange={(e) => setItemId(e.target.value)}>
            {items.map((it) => <option key={it.id} value={it.id}>{it.sku} — {it.name}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Satuan & Qty</label>
          <div className="flex gap-1">
            <select className="form-select" value={uomId} onChange={(e) => setUomId(e.target.value)}>
              {uoms.map((u) => <option key={u.id} value={u.id}>{u.code}</option>)}
            </select>
            <Input value={qty} onChange={(e) => setQty(e.target.value)} />
          </div>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Tanggal</label>
          <Input type="date" value={docDate} onChange={(e) => setDocDate(e.target.value)} />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Catatan</label>
          <Input value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="Opsional" />
        </div>
        <div className="md:col-span-4 flex items-center gap-3">
          <Button type="submit">Buat Draft Transfer</Button>
          {error && <p className="text-xs text-destructive">{error}</p>}
        </div>
      </form>

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Nomor</TableHead>
              <TableHead>Tanggal</TableHead>
              <TableHead>Asal → Tujuan</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {transfers.map((t) => (
              <TableRow key={t.id}>
                <TableCell className="font-medium tabular">{t.number ?? "(draft)"}</TableCell>
                <TableCell className="tabular">{t.docDate}</TableCell>
                <TableCell>
                  {warehouses.find((w) => w.id === t.fromWarehouseId)?.code ?? t.fromWarehouseId} →{" "}
                  {warehouses.find((w) => w.id === t.toWarehouseId)?.code ?? t.toWarehouseId}
                </TableCell>
                <TableCell><Badge variant="outline">{t.status}</Badge></TableCell>
                <TableCell>
                  {t.status === "draft" && (
                    <Button size="sm" variant="outline" onClick={() => onDispatch(t.id)}>Kirim (Transit)</Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
            {transfers.length === 0 && (
              <TableRow><TableCell colSpan={5} className="text-muted-foreground">Belum ada transfer stok.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
