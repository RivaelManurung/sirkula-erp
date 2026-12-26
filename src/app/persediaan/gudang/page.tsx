import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listWarehouses } from "@/domain/master/service"
import { listBranches } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { WarehouseClient } from "./warehouse-client"

export default async function GudangPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [warehouses, branches] = await Promise.all([
    listWarehouses(actor).catch(() => []),
    listBranches(actor).catch(() => []),
  ])
  return (
    <div className="space-y-4">
      <PageHeading
        title="Gudang (MD-02)"
        description="Daftar gudang biasa, transit, dan karantina per cabang."
      />
      <WarehouseClient
        initialWarehouses={warehouses}
        branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
      />
    </div>
  )
}
