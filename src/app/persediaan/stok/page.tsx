import { redirect } from "next/navigation"
import Link from "next/link"
import { getCurrentActor } from "@/domain/auth/authorize"
import { getStockBalanceReport, getStockCard } from "@/domain/inventory/service"
import { PageHeading } from "@/components/erp-ui"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { formatRupiahString } from "@/domain/shared/money"

export default async function StokPage({
  searchParams,
}: {
  searchParams: Promise<{ itemId?: string; warehouseId?: string }>
}) {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const sp = await searchParams
  const rows = await getStockBalanceReport(actor).catch(() => [])
  const card = sp.itemId
    ? await getStockCard(actor, { itemId: sp.itemId, warehouseId: sp.warehouseId }).catch(() => [])
    : []

  return (
    <div className="space-y-4">
      <PageHeading
        title="Saldo & Kartu Stok (RPT-04, INV-07)"
        description="Nilai stok per barang-gudang dengan HPP rata-rata bergerak."
      >
        <Button asChild variant="outline">
          <a href="/api/inventory/export?format=csv">Ekspor CSV</a>
        </Button>
        <Button asChild variant="outline">
          <a href="/api/inventory/export?format=xlsx">Ekspor Excel</a>
        </Button>
      </PageHeading>

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>SKU</TableHead>
              <TableHead>Barang</TableHead>
              <TableHead>Gudang</TableHead>
              <TableHead className="amount-cell">Qty</TableHead>
              <TableHead className="amount-cell">Rata-rata</TableHead>
              <TableHead className="amount-cell">Nilai</TableHead>
              <TableHead>Kartu</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((r) => (
              <TableRow key={`${r.itemId}-${r.warehouseId}`}>
                <TableCell className="font-medium">{r.sku}</TableCell>
                <TableCell>{r.itemName}</TableCell>
                <TableCell>{r.warehouseCode}</TableCell>
                <TableCell className="amount-cell tabular">{r.qty}</TableCell>
                <TableCell className="amount-cell tabular">{formatRupiahString(r.avgCost)}</TableCell>
                <TableCell className="amount-cell tabular">{formatRupiahString(r.value)}</TableCell>
                <TableCell>
                  <Link
                    href={`/persediaan/stok?itemId=${r.itemId}&warehouseId=${r.warehouseId}`}
                    className="text-link text-xs"
                  >
                    Lihat
                  </Link>
                </TableCell>
              </TableRow>
            ))}
            {rows.length === 0 && (
              <TableRow><TableCell colSpan={7} className="text-muted-foreground">Belum ada saldo stok.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      {sp.itemId && (
        <div className="panel overflow-x-auto">
          <div className="inner-heading">
            <h2>Kartu Stok (INV-07)</h2>
            <Link href="/persediaan/stok" className="text-xs text-link">Tutup</Link>
          </div>
          <Table className="erp-table">
            <TableHeader>
              <TableRow>
                <TableHead>Tanggal</TableHead>
                <TableHead>Seq</TableHead>
                <TableHead>Dokumen</TableHead>
                <TableHead>Gudang</TableHead>
                <TableHead className="amount-cell">Qty Delta</TableHead>
                <TableHead className="amount-cell">Biaya Satuan</TableHead>
                <TableHead className="amount-cell">Nilai Delta</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {card.map((c) => (
                <TableRow key={c.id}>
                  <TableCell className="tabular">{c.postingDate}</TableCell>
                  <TableCell className="tabular">{c.seq}</TableCell>
                  <TableCell>{c.docType}</TableCell>
                  <TableCell>{c.warehouseCode}</TableCell>
                  <TableCell className="amount-cell tabular">{c.qtyDelta}</TableCell>
                  <TableCell className="amount-cell tabular">{formatRupiahString(c.unitCost)}</TableCell>
                  <TableCell className="amount-cell tabular">{formatRupiahString(c.valueDelta)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  )
}
