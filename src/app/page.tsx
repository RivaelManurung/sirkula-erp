import { count, eq } from "drizzle-orm"
import Link from "next/link"
import { redirect } from "next/navigation"
import { db } from "@/db"
import { accountingPeriod, auditLog, backupLog, docRecord, jobRecord } from "@/db/schema"
import { getCurrentActor } from "@/domain/auth/authorize"
import { getCompanyProfile, listBranches } from "@/domain/system/admin-service"
import { runF0InvariantChecks } from "@/domain/system/invariants"
import { PageHeading, StatusBadge } from "@/components/erp-ui"

export const dynamic = "force-dynamic"

export default async function HomePage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const [company, branches, docsCount, openPeriodsCount, auditCount, backupsCount, failedJobs, invariants] =
    await Promise.all([
      getCompanyProfile(),
      listBranches(actor),
      db.select({ n: count() }).from(docRecord),
      db.select({ n: count() }).from(accountingPeriod).where(eq(accountingPeriod.status, "open")),
      db.select({ n: count() }).from(auditLog),
      db.select({ n: count() }).from(backupLog),
      db.select({ n: count() }).from(jobRecord).where(eq(jobRecord.status, "failed")),
      runF0InvariantChecks(),
    ])

  const allInvOk = invariants.every((i) => i.ok)

  return (
    <div className="grid gap-4">
      <PageHeading
        title="Beranda Fondasi (F0)"
        description={`${company?.name ?? "Sirkula ERP"} · Akses cabang: ${branches.map((b) => b.name).join(", ") || "Tidak ada"}`}
      />

      <div className="metric-grid">
        <Link href="/dokumen" className="panel metric-card">
          <span className="metric-label">Dokumen Fondasi</span>
          <span className="metric-value">{docsCount[0]?.n ?? 0}</span>
          <span className="metric-caption">ADM-06 · ADM-07</span>
        </Link>
        <Link href="/keuangan/periode" className="panel metric-card">
          <span className="metric-label">Periode Terbuka</span>
          <span className="metric-value">{openPeriodsCount[0]?.n ?? 0}</span>
          <span className="metric-caption">ADM-08</span>
        </Link>
        <Link href="/pengaturan/audit" className="panel metric-card">
          <span className="metric-label">Entri Audit Log</span>
          <span className="metric-value">{auditCount[0]?.n ?? 0}</span>
          <span className="metric-caption">ADM-04 append-only</span>
        </Link>
        <Link href="/pengaturan/sistem" className="panel metric-card">
          <span className="metric-label">Backup / Job Gagal</span>
          <span className="metric-value">
            {backupsCount[0]?.n ?? 0} / {failedJobs[0]?.n ?? 0}
          </span>
          <span className="metric-caption">ADM-09 · ADM-10</span>
        </Link>
      </div>

      <div className="panel p-4 grid gap-3">
        <div className="flex items-center justify-between">
          <div>
            <h2>Status Invariant Fondasi</h2>
            <p>Pemeriksaan langsung terhadap PostgreSQL.</p>
          </div>
          <StatusBadge status={allInvOk ? "Aman" : "Stok menipis"} />
        </div>
        <div className="grid gap-2">
          {invariants.map((inv) => (
            <div
              key={inv.id}
              className="flex items-center justify-between border-t border-border pt-2 text-xs"
            >
              <div>
                <strong className="font-mono mr-2">{inv.id}</strong>
                <span>{inv.label}</span>
              </div>
              <span className={inv.ok ? "text-emerald-700 font-semibold" : "text-red-700 font-semibold"}>
                {inv.ok ? "OK" : `Pelanggaran: ${inv.violations}`}
              </span>
            </div>
          ))}
        </div>
      </div>

      <div className="panel p-4 grid gap-2 text-xs">
        <h2>Pintasan Pengaturan F0</h2>
        <div className="flex flex-wrap gap-2 mt-1">
          <Link className="underline text-primary" href="/pengaturan/perusahaan">Perusahaan (ADM-05)</Link>
          <span>·</span>
          <Link className="underline text-primary" href="/pengaturan/cabang">Cabang (MD-01)</Link>
          <span>·</span>
          <Link className="underline text-primary" href="/pengaturan/pengguna">Pengguna & Peran (ADM-01/02/03)</Link>
          <span>·</span>
          <Link className="underline text-primary" href="/pengaturan/penomoran">Penomoran (ADM-06)</Link>
          <span>·</span>
          <Link className="underline text-primary" href="/pengaturan/sistem">Sistem & Backup (ADM-09/10)</Link>
        </div>
      </div>
    </div>
  )
}
