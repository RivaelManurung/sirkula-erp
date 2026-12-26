import { redirect } from "next/navigation"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import { listAppConfigs } from "@/domain/system/admin-service"
import { listBackupLogs } from "@/domain/system/backup"
import { listJobs } from "@/domain/system/jobs"
import { PageHeading } from "@/components/erp-ui"
import { SystemClient } from "./system-client"

export const dynamic = "force-dynamic"

export default async function SistemPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const canView = hasPermission(actor, "admin_settings:view")
  const [backups, jobs, configs] = canView
    ? await Promise.all([listBackupLogs(actor), listJobs(actor), listAppConfigs(actor)])
    : [[], [], []]

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Sistem, Backup & Antrean Job"
        description="ADM-09, ADM-10, dan daftar konfigurasi Lampiran A yang masih belum diverifikasi."
      />
      {!canView ? (
        <div className="panel p-6 text-xs text-muted-foreground">Anda tidak memiliki izin melihat halaman ini.</div>
      ) : (
        <SystemClient
          backups={backups.map((b) => ({
            ...b,
            createdAt: b.createdAt.toISOString(),
          }))}
          jobs={jobs.map((j) => ({
            ...j,
            createdAt: j.createdAt.toISOString(),
          }))}
          configs={configs}
          canOperate={hasPermission(actor, "admin_settings:post")}
        />
      )}
    </div>
  )
}
