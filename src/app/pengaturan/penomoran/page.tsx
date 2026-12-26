import { asc } from "drizzle-orm"
import { redirect } from "next/navigation"
import { db } from "@/db"
import { docCounter } from "@/db/schema"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import { listAllBranchesAdmin } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { NumberingClient } from "./numbering-client"

export const dynamic = "force-dynamic"

export default async function PenomoranPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const canView = hasPermission(actor, "admin_settings:view")
  const [counters, branches] = canView
    ? await Promise.all([
        db.select().from(docCounter).orderBy(asc(docCounter.docType), asc(docCounter.period)),
        listAllBranchesAdmin(actor),
      ])
    : [[], []]

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Penomoran Dokumen"
        description="ADM-06: Counter diambil secara atomik di dalam transaksi posting. Nomor batal tidak dipakai ulang."
      />
      {!canView ? (
        <div className="panel p-6 text-xs text-muted-foreground">Anda tidak memiliki izin melihat halaman ini.</div>
      ) : (
        <NumberingClient
          counters={counters}
          branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
          canEdit={hasPermission(actor, "admin_settings:create")}
        />
      )}
    </div>
  )
}
