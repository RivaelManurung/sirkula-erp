import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listTaxCodesWithRates } from "@/domain/master/service"
import { PageHeading } from "@/components/erp-ui"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export default async function PajakPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const codes = await listTaxCodesWithRates(actor).catch(() => [])

  return (
    <div className="space-y-4">
      <PageHeading
        title="Pengaturan Pajak (MD-10, TAX-01)"
        description="Tarif & faktor DPP disimpan bertanggal efektif di database (bukan di kode). Cek Lampiran A sebelum dipakai."
      />
      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kode</TableHead>
              <TableHead>Nama</TableHead>
              <TableHead>Tipe</TableHead>
              <TableHead>Tarif (%)</TableHead>
              <TableHead>Faktor DPP</TableHead>
              <TableHead>Berlaku Dari</TableHead>
              <TableHead>Dasar Hukum</TableHead>
              <TableHead>Status</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {codes.flatMap((c) =>
              c.rates.map((r) => (
                <TableRow key={r.id}>
                  <TableCell className="font-medium">{c.code}</TableCell>
                  <TableCell>{c.name}</TableCell>
                  <TableCell className="uppercase">{c.taxType}</TableCell>
                  <TableCell className="tabular">{r.ratePercent}%</TableCell>
                  <TableCell className="tabular">{r.dppNumerator}/{r.dppDenominator}</TableCell>
                  <TableCell className="tabular">{r.effectiveFrom}</TableCell>
                  <TableCell className="text-xs text-muted-foreground">{r.legalBasis ?? "—"}</TableCell>
                  <TableCell>
                    <Badge variant="outline">
                      {r.verified ? "Terverifikasi" : "belum diverifikasi"}
                    </Badge>
                  </TableCell>
                </TableRow>
              )),
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
