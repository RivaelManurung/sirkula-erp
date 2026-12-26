import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { getTrialBalance } from "@/domain/accounting/service"
import { PageHeading } from "@/components/erp-ui"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { formatRupiahString } from "@/domain/shared/money"

export default async function NeracaSaldoPage({
  searchParams,
}: {
  searchParams: Promise<{ asOfDate?: string }>
}) {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const sp = await searchParams
  const asOfDate = sp.asOfDate || new Date().toISOString().slice(0, 10)
  const tb = await getTrialBalance(actor, { asOfDate }).catch(() => ({
    asOfDate,
    branchId: null,
    rows: [],
    totalDebit: "0.00",
    totalCredit: "0.00",
    balanced: true,
  }))

  return (
    <div className="space-y-4">
      <PageHeading
        title="Neraca Saldo (FIN-03)"
        description={`Saldo per tanggal ${asOfDate}. Status: ${tb.balanced ? "Seimbang" : "Tidak seimbang"}.`}
      >
        <Badge variant="outline">{tb.balanced ? "INV-T02 Seimbang" : "SELISIH"}</Badge>
        <Button asChild variant="outline">
          <a href={`/api/accounting/trial-balance/export?format=csv&asOfDate=${asOfDate}`}>Ekspor CSV</a>
        </Button>
        <Button asChild variant="outline">
          <a href={`/api/accounting/trial-balance/export?format=xlsx&asOfDate=${asOfDate}`}>Ekspor Excel</a>
        </Button>
      </PageHeading>

      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kode</TableHead>
              <TableHead>Nama Akun</TableHead>
              <TableHead>Tipe</TableHead>
              <TableHead className="amount-cell">Debit</TableHead>
              <TableHead className="amount-cell">Kredit</TableHead>
              <TableHead className="amount-cell">Saldo Bersih</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {tb.rows.map((r) => (
              <TableRow key={r.accountId}>
                <TableCell className="tabular font-medium">{r.code}</TableCell>
                <TableCell>{r.name}</TableCell>
                <TableCell className="capitalize">{r.type}</TableCell>
                <TableCell className="amount-cell tabular">{formatRupiahString(r.debit)}</TableCell>
                <TableCell className="amount-cell tabular">{formatRupiahString(r.credit)}</TableCell>
                <TableCell className="amount-cell tabular">{formatRupiahString(r.balance)}</TableCell>
              </TableRow>
            ))}
            <TableRow className="font-semibold bg-muted/40">
              <TableCell colSpan={3}>Total</TableCell>
              <TableCell className="amount-cell tabular">{formatRupiahString(tb.totalDebit)}</TableCell>
              <TableCell className="amount-cell tabular">{formatRupiahString(tb.totalCredit)}</TableCell>
              <TableCell />
            </TableRow>
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
