import { redirect } from "next/navigation"
import { getCurrentActor, hasPermission } from "@/domain/auth/authorize"
import { listBranches } from "@/domain/system/admin-service"
import { listDocuments } from "@/domain/system/document-engine"
import { PageHeading } from "@/components/erp-ui"
import { DocClient } from "./doc-client"

export const dynamic = "force-dynamic"

export default async function DokumenPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const canView = hasPermission(actor, "documents:view")
  const [docs, branches] = canView
    ? await Promise.all([listDocuments(actor), listBranches(actor)])
    : [[], []]

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Siklus Dokumen Fondasi"
        description="ADM-06 & ADM-07: draft, ajukan, setujui (pemisahan tugas), posting idempoten, penomoran akhir, batal pembalik."
      />
      {!canView ? (
        <div className="panel p-6 text-xs text-muted-foreground">
          Anda tidak memiliki izin melihat dokumen fondasi.
        </div>
      ) : (
        <DocClient
          docs={docs.map((d) => ({
            id: d.id,
            docType: d.docType,
            number: d.number,
            branchId: d.branchId,
            docDate: d.docDate,
            postingDate: d.postingDate,
            status: d.status,
            version: d.version,
            totalAmount: d.totalAmount,
            notes: d.notes,
            createdBy: d.createdBy,
          }))}
          branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
          currentUserId={actor.id}
          canCreate={hasPermission(actor, "documents:create")}
          canApprove={hasPermission(actor, "documents:approve")}
          canPost={hasPermission(actor, "documents:post")}
          canCancel={hasPermission(actor, "documents:cancel")}
        />
      )}
    </div>
  )
}
