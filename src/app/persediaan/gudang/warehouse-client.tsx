"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import { createWarehouseAction } from "@/app/actions/f1"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

interface WarehouseRow {
  id: string
  code: string
  name: string
  branchId: string
  type: string
  active: boolean
}

export function WarehouseClient({
  initialWarehouses,
  branches,
}: {
  initialWarehouses: WarehouseRow[]
  branches: Array<{ id: string; code: string; name: string }>
}) {
  const router = useRouter()
  const [code, setCode] = useState("")
  const [name, setName] = useState("")
  const [branchId, setBranchId] = useState(branches[0]?.id ?? "")
  const [type, setType] = useState<"biasa" | "transit" | "karantina">("biasa")
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    setSaving(true)
    const res = await createWarehouseAction({ code, name, branchId, type })
    setSaving(false)
    if (!res.ok) {
      setError(res.error)
      return
    }
    setCode("")
    setName("")
    router.refresh()
  }

  return (
    <div className="space-y-4">
      <form onSubmit={onSubmit} className="panel p-4 flex flex-wrap gap-3 items-end">
        <div className="space-y-1">
          <label className="text-xs font-medium">Kode</label>
          <Input value={code} onChange={(e) => setCode(e.target.value)} placeholder="JKT-02" required />
        </div>
        <div className="space-y-1 flex-1 min-w-48">
          <label className="text-xs font-medium">Nama Gudang</label>
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Gudang Tambahan" required />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Cabang</label>
          <select className="form-select" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
            {branches.map((b) => (
              <option key={b.id} value={b.id}>{b.code} — {b.name}</option>
            ))}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Tipe</label>
          <select className="form-select" value={type} onChange={(e) => setType(e.target.value as "biasa" | "transit" | "karantina")}>
            <option value="biasa">Biasa</option>
            <option value="transit">Transit</option>
            <option value="karantina">Karantina</option>
          </select>
        </div>
        <Button type="submit" disabled={saving}>{saving ? "Menyimpan..." : "Tambah Gudang"}</Button>
        {error && <p className="w-full text-xs text-destructive">{error}</p>}
      </form>

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kode</TableHead>
              <TableHead>Nama</TableHead>
              <TableHead>Cabang</TableHead>
              <TableHead>Tipe</TableHead>
              <TableHead>Status</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {initialWarehouses.map((w) => (
              <TableRow key={w.id}>
                <TableCell className="font-medium">{w.code}</TableCell>
                <TableCell>{w.name}</TableCell>
                <TableCell>{branches.find((b) => b.id === w.branchId)?.code ?? w.branchId}</TableCell>
                <TableCell className="capitalize">{w.type}</TableCell>
                <TableCell><Badge variant="outline">{w.active ? "Aktif" : "Nonaktif"}</Badge></TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
