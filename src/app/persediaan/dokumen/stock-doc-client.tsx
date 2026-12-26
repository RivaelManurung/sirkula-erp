"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import { createStockDocumentAction, postStockDocumentAction } from "@/app/actions/f1"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export function StockDocClient({
  docs,
  items,
  uoms,
  warehouses,
  branches,
}: {
  docs: Array<{
    id: string
    docType: string
    number: string | null
    postingDate: string
    status: string
    reason: string | null
  }>
  items: Array<{ id: string; sku: string; name: string; baseUomId: string; trackingMode: string }>
  uoms: Array<{ id: string; code: string }>
  warehouses: Array<{ id: string; code: string; name: string; branchId: string }>
  branches: Array<{ id: string; code: string; name: string }>
}) {
  const router = useRouter()
  const [docType, setDocType] = useState<"OPENING_STOCK" | "STOCK_ADJUSTMENT" | "STOCK_COUNT">("OPENING_STOCK")
  const [branchId, setBranchId] = useState(branches[0]?.id ?? "")
  const [warehouseId, setWarehouseId] = useState(warehouses[0]?.id ?? "")
  const [postingDate, setPostingDate] = useState("2026-12-26")
  const [reason, setReason] = useState("")
  const [itemId, setItemId] = useState(items[0]?.id ?? "")
  const [uomId, setUomId] = useState(uoms[0]?.id ?? "uom-pcs")
  const [qty, setQty] = useState("10")
  const [unitCost, setUnitCost] = useState("10000")
  const [batchCode, setBatchCode] = useState("")
  const [expiryDate, setExpiryDate] = useState("")
  const [serialCodes, setSerialCodes] = useState("")
  const [error, setError] = useState<string | null>(null)

  async function onCreate(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    const serials = serialCodes
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await createStockDocumentAction({
      docType,
      branchId,
      warehouseId,
      docDate: postingDate,
      postingDate,
      reason: reason || (docType === "OPENING_STOCK" ? "Saldo awal stok" : ""),
      blindCount: docType === "STOCK_COUNT",
      lines: [
        {
          itemId,
          uomId,
          qty: docType === "STOCK_COUNT" ? undefined : qty,
          countedQty: docType === "STOCK_COUNT" ? qty : undefined,
          unitCost,
          batchCode: batchCode || null,
          expiryDate: expiryDate || null,
          serialCodes: serials,
        },
      ],
    })
    if (!res.ok) {
      setError(res.error)
      return
    }
    setReason("")
    setBatchCode("")
    setSerialCodes("")
    router.refresh()
  }

  async function onPost(id: string) {
    setError(null)
    const res = await postStockDocumentAction(id, `ui-${id}`)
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
          <label className="text-xs font-medium">Jenis Dokumen</label>
          <select className="form-select w-full" value={docType} onChange={(e) => setDocType(e.target.value as typeof docType)}>
            <option value="OPENING_STOCK">Saldo Awal Stok (INV-03)</option>
            <option value="STOCK_ADJUSTMENT">Penyesuaian Stok (INV-04)</option>
            <option value="STOCK_COUNT">Stok Opname (INV-06)</option>
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Cabang</label>
          <select className="form-select w-full" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
            {branches.map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Gudang</label>
          <select className="form-select w-full" value={warehouseId} onChange={(e) => setWarehouseId(e.target.value)}>
            {warehouses.filter((w) => w.branchId === branchId).map((w) => (
              <option key={w.id} value={w.id}>{w.code} — {w.name}</option>
            ))}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Tanggal Posting</label>
          <Input type="date" value={postingDate} onChange={(e) => setPostingDate(e.target.value)} required />
        </div>
        <div className="space-y-1 md:col-span-2">
          <label className="text-xs font-medium">Barang</label>
          <select className="form-select w-full" value={itemId} onChange={(e) => setItemId(e.target.value)}>
            {items.map((it) => <option key={it.id} value={it.id}>{it.sku} — {it.name} ({it.trackingMode})</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Satuan</label>
          <select className="form-select w-full" value={uomId} onChange={(e) => setUomId(e.target.value)}>
            {uoms.map((u) => <option key={u.id} value={u.id}>{u.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">{docType === "STOCK_COUNT" ? "Qty Fisik" : "Qty"}</label>
          <Input value={qty} onChange={(e) => setQty(e.target.value)} required />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Biaya/Satuan Dasar</label>
          <Input value={unitCost} onChange={(e) => setUnitCost(e.target.value)} />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Alasan</label>
          <Input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Wajib untuk penyesuaian" />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Batch / Kedaluwarsa</label>
          <div className="flex gap-1">
            <Input value={batchCode} onChange={(e) => setBatchCode(e.target.value)} placeholder="LOT-01" />
            <Input type="date" value={expiryDate} onChange={(e) => setExpiryDate(e.target.value)} />
          </div>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Nomor Seri (koma)</label>
          <Input value={serialCodes} onChange={(e) => setSerialCodes(e.target.value)} placeholder="SN-01, SN-02" />
        </div>
        <div className="md:col-span-4 flex items-center gap-3">
          <Button type="submit">Simpan Draft</Button>
          {error && <p className="text-xs text-destructive">{error}</p>}
        </div>
      </form>

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Nomor</TableHead>
              <TableHead>Jenis</TableHead>
              <TableHead>Tanggal</TableHead>
              <TableHead>Alasan</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {docs.map((d) => (
              <TableRow key={d.id}>
                <TableCell className="font-medium tabular">{d.number ?? "(draft)"}</TableCell>
                <TableCell>{d.docType}</TableCell>
                <TableCell className="tabular">{d.postingDate}</TableCell>
                <TableCell>{d.reason ?? "—"}</TableCell>
                <TableCell><Badge variant="outline">{d.status}</Badge></TableCell>
                <TableCell>
                  {["draft", "counting", "reviewed"].includes(d.status) && (
                    <Button size="sm" variant="outline" onClick={() => onPost(d.id)}>Posting</Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
            {docs.length === 0 && (
              <TableRow><TableCell colSpan={6} className="text-muted-foreground">Belum ada dokumen stok.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
