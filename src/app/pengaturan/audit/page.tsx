import { desc } from "drizzle-orm"
import { redirect } from "next/navigation"
import { db } from "@/db"
import { auditLog } from "@/db/schema"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import { PageHeading } from "@/components/erp-ui"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export const dynamic = "force-dynamic"

export default async function AuditPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const canView = hasPermission(actor, "audit_log:view")
  const canExport = hasPermission(actor, "audit_log:export")
  const rows = canView
    ? await db.select().from(auditLog).orderBy(desc(auditLog.at)).limit(100)
    : []

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Audit Log"
        description="ADM-04: Catatan aktivitas append-only. Role aplikasi tidak dapat mengubah atau menghapus baris."
      >
        {canExport && (
          <Button asChild variant="outline" size="sm">
            <a href="/api/audit/export">Ekspor CSV</a>
          </Button>
        )}
      </PageHeading>

      {!canView ? (
        <div className="panel p-6 text-xs text-muted-foreground">Anda tidak memiliki izin melihat audit log.</div>
      ) : (
        <div className="panel overflow-hidden">
          <Table className="erp-table">
            <TableHeader>
              <TableRow>
                <TableHead>Waktu</TableHead>
                <TableHead>Aktor</TableHead>
                <TableHead>Aksi</TableHead>
                <TableHead>Entitas</TableHead>
                <TableHead>ID</TableHead>
                <TableHead>Alasan</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((r) => (
                <TableRow key={r.id}>
                  <TableCell className="text-xs tabular whitespace-nowrap">
                    {r.at.toISOString().replace("T", " ").slice(0, 19)}
                  </TableCell>
                  <TableCell className="text-xs">{r.actorEmail ?? r.actorId ?? "sistem"}</TableCell>
                  <TableCell className="font-mono text-xs">{r.action}</TableCell>
                  <TableCell className="font-mono text-xs">{r.entity}</TableCell>
                  <TableCell className="font-mono text-xs">{r.entityId ?? "—"}</TableCell>
                  <TableCell className="text-xs text-muted-foreground">{r.reason ?? "—"}</TableCell>
                </TableRow>
              ))}
              {rows.length === 0 && (
                <TableRow>
                  <TableCell colSpan={6} className="text-center text-xs text-muted-foreground py-6">
                    Belum ada catatan audit.
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  )
}
