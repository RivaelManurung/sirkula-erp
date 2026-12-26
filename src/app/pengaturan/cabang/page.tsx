import { redirect } from "next/navigation"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import { listAllBranchesAdmin, listBranches } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { BranchClient } from "./branch-client"

export const dynamic = "force-dynamic"

export default async function CabangPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const branches = hasPermission(actor, "branches:view")
    ? await listAllBranchesAdmin(actor)
    : await listBranches(actor)

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Cabang"
        description="MD-01: Alamat, NITKU, seri dokumen, dan tautan ekspor/cetak bercakupan cabang (AC-11)."
      />
      <BranchClient
        branches={branches}
        canCreate={hasPermission(actor, "branches:create")}
      />
    </div>
  )
}
