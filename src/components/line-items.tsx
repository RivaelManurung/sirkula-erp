"use client"

import { Plus, Trash2 } from "lucide-react"
import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { lineTotal, type Entry, type LineItem } from "@/lib/catalog"
import { idr, rupiah } from "@/lib/demo"

const blank = { sku: "", quantity: 1, price: 0 }

export function OrderLines({ lines, products, onChange }: { lines: LineItem[]; products: Entry[]; onChange?: (lines: LineItem[]) => void }) {
  const total = lines.reduce((sum, item) => sum + lineTotal(item), 0)
  const editable = Boolean(onChange)
  function setLine(index: number, patch: Partial<LineItem>) {
    onChange?.(lines.map((line, number) => index === number ? { ...line, ...patch } : line))
  }
  return <div className="order-lines">
    <div className="line-section-heading"><h3>Rincian barang</h3>{editable && <Button variant="outline" type="button" onClick={() => onChange?.([...lines, { ...blank }])}><Plus size={15} />Tambah baris</Button>}</div>
    <Table className="erp-table line-table">
      <TableHeader><TableRow><TableHead>Produk</TableHead><TableHead className="amount-cell">Jumlah</TableHead><TableHead className="amount-cell">Harga satuan</TableHead><TableHead className="amount-cell">Subtotal</TableHead>{editable && <TableHead className="row-end"><span className="sr-only">Hapus baris</span></TableHead>}</TableRow></TableHeader>
      <TableBody>{lines.map((line, index) => {
        const product = products.find(({ id }) => id === line.sku)
        return <TableRow key={index}>
          <TableCell>{editable ? <select required className="form-select" aria-label={`Produk baris ${index + 1}`} value={line.sku} onChange={(event) => setLine(index, { sku: event.target.value })}>
            <option value="" disabled>Pilih produk</option>
            {products.map(({ id, values }) => <option key={id} value={id}>{values.name} ({id})</option>)}
          </select> : product ? <Link className="text-link" href={`/persediaan/${product.id}`}>{product.values.name}</Link> : line.sku}</TableCell>
          <TableCell className="amount-cell">{editable ? <Input type="number" min={1} step={1} required value={line.quantity || ""} aria-label={`Jumlah baris ${index + 1}`} onChange={(event) => setLine(index, { quantity: Number(event.target.value) })} /> : idr.format(line.quantity)}</TableCell>
          <TableCell className="amount-cell">{editable ? <Input type="number" min={0} step={1} required value={line.price} aria-label={`Harga baris ${index + 1}`} onChange={(event) => setLine(index, { price: Number(event.target.value) })} /> : rupiah(line.price)}</TableCell>
          <TableCell className="amount-cell">{rupiah(lineTotal(line))}</TableCell>
          {editable && <TableCell className="row-end"><Button type="button" variant="ghost" size="icon-sm" aria-label={`Hapus baris ${index + 1}`} onClick={() => onChange?.(lines.filter((_, number) => index !== number))}><Trash2 size={15} /></Button></TableCell>}
        </TableRow>
      })}</TableBody>
    </Table>
    <div className="line-total"><span>Total barang</span><strong>{rupiah(total)}</strong></div>
  </div>
}
