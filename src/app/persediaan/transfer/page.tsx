import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listStockTransfers } from "@/domain/inventory/service"
import { listItems, listUoms, listWarehouses } from "@/domain/master/service"
import { listBranches } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { TransferClient } from "./transfer-client"

export default async function TransferPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [transfers, items, uoms, warehouses, branches] = await Promise.all([
    listStockTransfers(actor).catch(() => []),
    listItems(actor).catch(() => []),
    listUoms(actor).catch(() => []),
    listWarehouses(actor).catch(() => []),
    listBranches(actor).catch(() => []),
  ])
  return (
    <div className="space-y-4">
      <PageHeading
        title="Transfer Stok Dua Langkah (INV-05)"
        description="Kirim ke gudang transit (dalam perjalanan), lalu terima di gudang tujuan."
      />
      <TransferClient
        transfers={transfers}
        items={items}
        uoms={uoms}
        warehouses={warehouses}
        branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
      />
    </div>
  )
}
