import { redirect } from "next/navigation"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import {
  listAllBranchesAdmin,
  listRolesWithPermissions,
  listUsersWithAssignments,
} from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { UsersClient } from "./users-client"

export const dynamic = "force-dynamic"

export default async function PenggunaPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const canView = hasPermission(actor, "admin_settings:view")
  const [users, roles, branches] = canView
    ? await Promise.all([
        listUsersWithAssignments(actor),
        listRolesWithPermissions(actor),
        listAllBranchesAdmin(actor),
      ])
    : [[], [], []]

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Pengguna, Peran & Cabang"
        description="ADM-01, ADM-02, ADM-03: Kelola akses peran, batas cabang, pencabutan sesi, dan peringatan pemisahan tugas."
      />
      {!canView ? (
        <div className="panel p-6 text-xs text-muted-foreground">Anda tidak memiliki izin melihat halaman ini.</div>
      ) : (
        <UsersClient
          users={users.map((u) => ({
            ...u,
            lockedUntil: u.lockedUntil ? u.lockedUntil.toISOString() : null,
          }))}
          roles={roles.map((r) => ({ id: r.id, code: r.code, name: r.name }))}
          branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
          canCreate={hasPermission(actor, "admin_settings:create")}
          canRevoke={hasPermission(actor, "admin_settings:cancel")}
        />
      )}
    </div>
  )
}
