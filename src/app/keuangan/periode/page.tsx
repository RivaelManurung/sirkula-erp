import { redirect } from "next/navigation"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import { listPeriods } from "@/domain/system/period"
import { PageHeading } from "@/components/erp-ui"
import { PeriodClient } from "./period-client"

export const dynamic = "force-dynamic"

export default async function PeriodePage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const canView = hasPermission(actor, "accounting:view")
  const periods = canView ? await listPeriods() : []

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Periode Akuntansi"
        description="ADM-08: Posting dan pembatalan di periode terkunci selalu ditolak oleh server."
      />
      {!canView ? (
        <div className="panel p-6 text-xs text-muted-foreground">Anda tidak memiliki izin melihat periode akuntansi.</div>
      ) : (
        <PeriodClient
          periods={periods.map((p) => ({
            id: p.id,
            code: p.code,
            name: p.name,
            startDate: p.startDate,
            endDate: p.endDate,
            status: p.status,
            reopenReason: p.reopenReason,
          }))}
          canCreate={hasPermission(actor, "accounting:create")}
          canLock={hasPermission(actor, "accounting:post")}
          canReopen={hasPermission(actor, "accounting:cancel")}
        />
      )}
    </div>
  )
}
