import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listParties, listPaymentTerms } from "@/domain/master/service"
import { PageHeading } from "@/components/erp-ui"
import { PartiesClient } from "./parties-client"

export default async function KontakPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [parties, terms] = await Promise.all([
    listParties(actor).catch(() => []),
    listPaymentTerms(actor).catch(() => []),
  ])
  return (
    <div className="space-y-4">
      <PageHeading
        title="Kontak (MD-06, MD-07)"
        description="Pelanggan & pemasok beserta NPWP/NIK/NITKU dan termin pembayaran."
      />
      <PartiesClient initialParties={parties} terms={terms} />
    </div>
  )
}
