import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listAccountMappings } from "@/domain/accounting/service"
import { PageHeading } from "@/components/erp-ui"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export default async function PemetaanAkunPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const mappings = await listAccountMappings(actor).catch(() => [])

  return (
    <div className="space-y-4">
      <PageHeading
        title="Pemetaan Akun Default (MD-09)"
        description="Akun default per transaksi. Wajib divalidasi akuntan (Lampiran A V-01)."
      />
      <div className="panel overflow-x-auto">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kunci</TableHead>
              <TableHead>Label</TableHead>
              <TableHead>Akun</TableHead>
              <TableHead>Status</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {mappings.map((m) => (
              <TableRow key={m.id}>
                <TableCell className="font-mono text-xs">{m.key}</TableCell>
                <TableCell>{m.label}</TableCell>
                <TableCell className="tabular">{m.accountCode} — {m.accountName}</TableCell>
                <TableCell>
                  <Badge variant="outline">
                    {m.verified ? "Terverifikasi" : "belum diverifikasi"}
                  </Badge>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
