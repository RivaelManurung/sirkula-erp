import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listStockDocuments } from "@/domain/inventory/service"
import { listItems, listUoms, listWarehouses } from "@/domain/master/service"
import { listBranches } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { StockDocClient } from "./stock-doc-client"

export default async function StockDocsPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [docs, items, uoms, warehouses, branches] = await Promise.all([
    listStockDocuments(actor).catch(() => []),
    listItems(actor).catch(() => []),
    listUoms(actor).catch(() => []),
    listWarehouses(actor).catch(() => []),
    listBranches(actor).catch(() => []),
  ])
  return (
    <div className="space-y-4">
      <PageHeading
        title="Saldo Awal, Penyesuaian & Opname (INV-03, INV-04, INV-06)"
        description="Buat draft dokumen stok dan posting ke stock ledger & buku besar."
      />
      <StockDocClient
        docs={docs}
        items={items}
        uoms={uoms}
        warehouses={warehouses}
        branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
      />
    </div>
  )
}
