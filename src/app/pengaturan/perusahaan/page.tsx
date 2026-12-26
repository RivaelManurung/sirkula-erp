import { redirect } from "next/navigation"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import { getCompanyProfile } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { CompanyClient } from "./company-client"

export const dynamic = "force-dynamic"

export default async function PerusahaanPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const company = await getCompanyProfile()

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Profil Perusahaan"
        description="ADM-05: Identitas, NPWP, status PKP, rezim PPh, dan kop dokumen."
      />
      {company ? (
        <CompanyClient
          company={company}
          canEdit={hasPermission(actor, "admin_settings:create")}
        />
      ) : (
        <div className="panel p-6 text-xs text-muted-foreground">Profil perusahaan belum di-seed.</div>
      )}
    </div>
  )
}
