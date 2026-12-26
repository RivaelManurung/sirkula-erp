import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listImportBatches } from "@/domain/system/import-service"
import { listBranches } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { ImportClient } from "./import-client"

export default async function ImporPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [batches, branches] = await Promise.all([
    listImportBatches(actor).catch(() => []),
    listBranches(actor).catch(() => []),
  ])
  return (
    <div className="space-y-4">
      <PageHeading
        title="Impor Saldo Awal Stok (ADM-11, AC-16)"
        description="Unggah CSV/ExcelJS, validasi per baris, pratinjau, lalu commit sebagai draft (BR-12). File duplikat ditolak otomatis."
      />
      <ImportClient
        batches={batches}
        branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
      />
    </div>
  )
}
