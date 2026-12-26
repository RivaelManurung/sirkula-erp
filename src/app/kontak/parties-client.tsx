"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import { createPartyAction } from "@/app/actions/f1"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export function PartiesClient({
  initialParties,
  terms,
}: {
  initialParties: Array<{
    id: string
    code: string
    name: string
    type: string
    npwp: string | null
    phone: string | null
    creditLimit: string
  }>
  terms: Array<{ id: string; code: string; name: string; days: number }>
}) {
  const router = useRouter()
  const [code, setCode] = useState("")
  const [name, setName] = useState("")
  const [type, setType] = useState<"customer" | "supplier" | "both">("customer")
  const [npwp, setNpwp] = useState("")
  const [paymentTermId, setPaymentTermId] = useState(terms[0]?.id ?? "")
  const [error, setError] = useState<string | null>(null)

  async function onCreate(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    const res = await createPartyAction({
      code,
      name,
      type,
      npwp: npwp || null,
      paymentTermId: paymentTermId || null,
    })
    if (!res.ok) {
      setError(res.error)
      return
    }
    setCode("")
    setName("")
    setNpwp("")
    router.refresh()
  }

  return (
    <div className="space-y-4">
      <form onSubmit={onCreate} className="panel p-4 flex flex-wrap gap-3 items-end">
        <div className="space-y-1">
          <label className="text-xs font-medium">Kode</label>
          <Input value={code} onChange={(e) => setCode(e.target.value)} placeholder="PEL-001" required />
        </div>
        <div className="space-y-1 flex-1 min-w-48">
          <label className="text-xs font-medium">Nama</label>
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="PT Contoh Jaya" required />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Tipe</label>
          <select className="form-select" value={type} onChange={(e) => setType(e.target.value as "customer" | "supplier" | "both")}>
            <option value="customer">Pelanggan</option>
            <option value="supplier">Pemasok</option>
            <option value="both">Keduanya</option>
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">NPWP</label>
          <Input value={npwp} onChange={(e) => setNpwp(e.target.value)} placeholder="Opsional" />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Termin</label>
          <select className="form-select" value={paymentTermId} onChange={(e) => setPaymentTermId(e.target.value)}>
            {terms.map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
          </select>
        </div>
        <Button type="submit">Tambah Kontak</Button>
        {error && <p className="w-full text-xs text-destructive">{error}</p>}
      </form>

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kode</TableHead>
              <TableHead>Nama</TableHead>
              <TableHead>Tipe</TableHead>
              <TableHead>NPWP</TableHead>
              <TableHead>Telepon</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {initialParties.map((p) => (
              <TableRow key={p.id}>
                <TableCell className="font-medium">{p.code}</TableCell>
                <TableCell>{p.name}</TableCell>
                <TableCell><Badge variant="outline" className="capitalize">{p.type}</Badge></TableCell>
                <TableCell className="tabular">{p.npwp ?? "—"}</TableCell>
                <TableCell>{p.phone ?? "—"}</TableCell>
              </TableRow>
            ))}
            {initialParties.length === 0 && (
              <TableRow><TableCell colSpan={5} className="text-muted-foreground">Belum ada kontak.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
