import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listAccounts } from "@/domain/accounting/service"
import { listDimensions } from "@/domain/master/service"
import { PageHeading } from "@/components/erp-ui"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export default async function BaganAkunPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [accounts, dimensions] = await Promise.all([
    listAccounts(actor).catch(() => []),
    listDimensions(actor).catch(() => []),
  ])

  return (
    <div className="space-y-4">
      <PageHeading
        title="Bagan Akun / COA (MD-08, MD-11)"
        description="Template COA Indonesia — wajib divalidasi akuntan sebelum go-live (Lampiran A V-01)."
      />
      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kode</TableHead>
              <TableHead>Nama Akun</TableHead>
              <TableHead>Tipe</TableHead>
              <TableHead>Normal</TableHead>
              <TableHead>Kontrol</TableHead>
              <TableHead>Verifikasi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {accounts.map((a) => (
              <TableRow key={a.id} className={a.isGroup ? "bg-muted/40 font-semibold" : ""}>
                <TableCell className="tabular">{a.code}</TableCell>
                <TableCell>{a.isGroup ? a.name : `— ${a.name}`}</TableCell>
                <TableCell className="capitalize">{a.type}</TableCell>
                <TableCell className="capitalize">{a.normalBalance}</TableCell>
                <TableCell>{a.isControl ? <Badge variant="outline">{a.controlType}</Badge> : "—"}</TableCell>
                <TableCell>
                  <Badge variant="outline">
                    {a.verified ? "Terverifikasi" : "belum diverifikasi"}
                  </Badge>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>

      <div className="panel overflow-x-auto">
        <div className="inner-heading">
          <h2>Dimensi Jurnal (MD-11)</h2>
        </div>
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Tipe</TableHead>
              <TableHead>Kode</TableHead>
              <TableHead>Nama</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {dimensions.map((d) => (
              <TableRow key={d.id}>
                <TableCell className="capitalize">{d.type}</TableCell>
                <TableCell className="font-medium">{d.code}</TableCell>
                <TableCell>{d.name}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
