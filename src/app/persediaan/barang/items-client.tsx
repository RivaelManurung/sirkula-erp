"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import { addItemUomAction, createItemAction } from "@/app/actions/f1"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export function ItemsClient({
  initialItems,
  uoms,
  categories,
}: {
  initialItems: Array<{
    id: string
    sku: string
    name: string
    type: string
    baseUomId: string
    trackingMode: string
    baseUomLocked: boolean
    active: boolean
  }>
  uoms: Array<{ id: string; code: string; name: string }>
  categories: Array<{ id: string; code: string; name: string }>
}) {
  const router = useRouter()
  const [sku, setSku] = useState("")
  const [name, setName] = useState("")
  const [baseUomId, setBaseUomId] = useState(uoms[0]?.id ?? "uom-pcs")
  const [categoryId, setCategoryId] = useState(categories[0]?.id ?? "")
  const [trackingMode, setTrackingMode] = useState<"none" | "batch" | "serial">("none")
  const [error, setError] = useState<string | null>(null)
  const [msg, setMsg] = useState<string | null>(null)

  const [convItemId, setConvItemId] = useState(initialItems[0]?.id ?? "")
  const [convUomId, setConvUomId] = useState(uoms[1]?.id ?? "uom-dus")
  const [convFactor, setConvFactor] = useState("12")

  async function onCreate(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    setMsg(null)
    const res = await createItemAction({
      sku,
      name,
      baseUomId,
      categoryId: categoryId || null,
      trackingMode,
      type: "stok",
    })
    if (!res.ok) {
      setError(res.error)
      return
    }
    setSku("")
    setName("")
    setMsg("Barang berhasil disimpan.")
    router.refresh()
  }

  async function onAddConv(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    setMsg(null)
    const res = await addItemUomAction({
      itemId: convItemId,
      uomId: convUomId,
      conversionFactor: convFactor,
    })
    if (!res.ok) {
      setError(res.error)
      return
    }
    setMsg("Konversi satuan ditambahkan.")
    router.refresh()
  }

  return (
    <div className="space-y-4">
      <form onSubmit={onCreate} className="panel p-4 flex flex-wrap gap-3 items-end">
        <div className="space-y-1">
          <label className="text-xs font-medium">SKU</label>
          <Input value={sku} onChange={(e) => setSku(e.target.value)} placeholder="BRG-001" required />
        </div>
        <div className="space-y-1 flex-1 min-w-48">
          <label className="text-xs font-medium">Nama Barang</label>
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Beras Premium 5kg" required />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Kategori</label>
          <select className="form-select" value={categoryId} onChange={(e) => setCategoryId(e.target.value)}>
            {categories.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Satuan Dasar</label>
          <select className="form-select" value={baseUomId} onChange={(e) => setBaseUomId(e.target.value)}>
            {uoms.map((u) => <option key={u.id} value={u.id}>{u.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Lacak</label>
          <select className="form-select" value={trackingMode} onChange={(e) => setTrackingMode(e.target.value as "none" | "batch" | "serial")}>
            <option value="none">Tanpa Lacak</option>
            <option value="batch">Batch & Kedaluwarsa</option>
            <option value="serial">Nomor Seri</option>
          </select>
        </div>
        <Button type="submit">Tambah Barang</Button>
      </form>

      {initialItems.length > 0 && (
        <form onSubmit={onAddConv} className="panel p-4 flex flex-wrap gap-3 items-end">
          <div className="text-xs font-semibold w-full">Tambah Konversi Satuan (MD-04)</div>
          <select className="form-select" value={convItemId} onChange={(e) => setConvItemId(e.target.value)}>
            {initialItems.map((it) => <option key={it.id} value={it.id}>{it.sku} — {it.name}</option>)}
          </select>
          <select className="form-select" value={convUomId} onChange={(e) => setConvUomId(e.target.value)}>
            {uoms.map((u) => <option key={u.id} value={u.id}>{u.code}</option>)}
          </select>
          <Input className="w-28" value={convFactor} onChange={(e) => setConvFactor(e.target.value)} placeholder="12" />
          <Button type="submit" variant="outline">Simpan Konversi</Button>
        </form>
      )}

      {error && <p className="text-xs text-destructive">{error}</p>}
      {msg && <p className="text-xs text-emerald-700">{msg}</p>}

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>SKU</TableHead>
              <TableHead>Nama Barang</TableHead>
              <TableHead>Satuan Dasar</TableHead>
              <TableHead>Mode Lacak</TableHead>
              <TableHead>Status Satuan</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {initialItems.map((it) => (
              <TableRow key={it.id}>
                <TableCell className="font-medium">{it.sku}</TableCell>
                <TableCell>{it.name}</TableCell>
                <TableCell>{uoms.find((u) => u.id === it.baseUomId)?.code ?? it.baseUomId}</TableCell>
                <TableCell className="capitalize">{it.trackingMode}</TableCell>
                <TableCell>
                  <Badge variant="outline">{it.baseUomLocked ? "Terkunci (terpakai)" : "Bebas"}</Badge>
                </TableCell>
              </TableRow>
            ))}
            {initialItems.length === 0 && (
              <TableRow><TableCell colSpan={5} className="text-muted-foreground">Belum ada barang.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
