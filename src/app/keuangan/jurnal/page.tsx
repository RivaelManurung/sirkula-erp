import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listAccounts, listJournalDrafts, listJournalEntries } from "@/domain/accounting/service"
import { listBranches } from "@/domain/system/admin-service"
import { PageHeading } from "@/components/erp-ui"
import { JournalClient } from "./journal-client"

export default async function JurnalPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [accounts, drafts, entries, branches] = await Promise.all([
    listAccounts(actor).catch(() => []),
    listJournalDrafts(actor).catch(() => []),
    listJournalEntries(actor).catch(() => []),
    listBranches(actor).catch(() => []),
  ])
  const postableAccounts = accounts.filter((a) => !a.isGroup && !a.isControl)
  return (
    <div className="space-y-4">
      <PageHeading
        title="Jurnal Umum (FIN-01, FIN-02, FIN-14)"
        description="Buku besar append-only. Jurnal manual dilarang menyentuh akun kontrol/persediaan (BR-08)."
      />
      <JournalClient
        accounts={postableAccounts.map((a) => ({ id: a.id, code: a.code, name: a.name }))}
        drafts={drafts}
        entries={entries}
        branches={branches.map((b) => ({ id: b.id, code: b.code, name: b.name }))}
      />
    </div>
  )
}
