"use client";

import { showDate } from "@/lib/business-date";
import { useState } from "react";
import { CircleAlert, Plus, ShieldAlert, Target as TargetIcon } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { options, post, useList, type Named } from "./shared";

type Target = {
  id: string; branchId: string; branchName: string; userId: string; userName: string; periodStart: string; periodEnd: string;
  targetAmount: string; commissionPercent: string; paidBaseAmount: string; commissionAmount: string;
  achievementPercent: string; version: number;
};
type Invoice = { id: string; docNumber: string; customerName: string; paidDate: string; baseAmount: string };

export function SalesTargetsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [revision, setRevision] = useState(0);
  const [form, setForm] = useState<{ row?: Target } | null>(null);
  const [detail, setDetail] = useState<Target>();
  const { rows, problem } = useList<Target>("/crm/targets", revision);
  const { rows: invoices, problem: detailProblem } = useList<Invoice>(detail ? `/crm/targets/${encodeURIComponent(detail.id)}/invoices` : null, revision);
  const { rows: branches = [] } = useList<Named>("/branches");
  const { rows: owners = [] } = useList<Named>("/crm/owners");

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, "sales_orders:approve");
  const row = form?.row;

  return <>
    <PageHeader title={screen.title}>
      {canEdit && <button type="button" className="button primary" onClick={() => setForm({})}><Plus size={15} /> Tambah target</button>}
    </PageHeader>
    <p className="notice">Komisi dihitung dari faktur yang lunas dalam periode, nilai di luar pajak setelah nota kredit.</p>
    {(problem || detailProblem) && <div className="form-message" role="alert"><p>{problem || detailProblem}</p></div>}

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat target…" />
      : rows.length === 0 ? <EmptyState icon={TargetIcon} title="Belum ada target" />
      : <DataTable listTools rows={rows} title="Target dan komisi" columns={[
        { key: "userName", label: "Sales", render: (r) => r.userName },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "periodStart", label: "Mulai", render: (r) => showDate(r.periodStart) },
        { key: "periodEnd", label: "Sampai", render: (r) => showDate(r.periodEnd) },
        { key: "targetAmount", label: "Target", numeric: true, render: (r) => formatDecimal(r.targetAmount) },
        { key: "paidBaseAmount", label: "Faktur lunas", numeric: true, render: (r) => formatDecimal(r.paidBaseAmount) },
        { key: "achievementPercent", label: "Capaian (%)", numeric: true, render: (r) => formatDecimal(r.achievementPercent) },
        { key: "commissionPercent", label: "Komisi (%)", numeric: true, render: (r) => formatDecimal(r.commissionPercent) },
        { key: "commissionAmount", label: "Nilai komisi", numeric: true, render: (r) => formatDecimal(r.commissionAmount) },
        { key: "actions", label: "Aksi", render: (r) => <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
          <button type="button" className="button" onClick={() => setDetail(r)}>Rincian</button>
          {canEdit && <button type="button" className="button" onClick={() => setForm({ row: r })}>Ubah</button>}
        </div> },
      ]} />}

    {detail && invoices && <>
      <section className="page-section"><h2>Faktur lunas · {detail.userName} · {detail.periodStart} s.d. {detail.periodEnd}</h2>
        {invoices.length === 0 && <p className="muted">Belum ada faktur lunas pada periode ini.</p>}
      </section>
      {invoices.length > 0 && <DataTable rows={invoices} title="Faktur lunas" columns={[
        { key: "docNumber", label: "Nomor", render: (r) => r.docNumber },
        { key: "customerName", label: "Pelanggan", render: (r) => r.customerName },
        { key: "paidDate", label: "Tanggal lunas", render: (r) => showDate(r.paidDate) },
        { key: "baseAmount", label: "Dasar komisi", numeric: true, sum: true, render: (r) => formatDecimal(r.baseAmount) },
      ]} />}
    </>}

    {form && <DocumentForm
      title={row ? "Ubah target" : "Tambah target"}
      description={row ? `${row.userName} · ${row.branchName}` : undefined}
      fields={[
        ...(row ? [] : [
          { name: "branchId", label: "Cabang", kind: "select" as const, required: true, options: options(branches) },
          { name: "userId", label: "Sales", kind: "select" as const, required: true, options: options(owners) },
        ]),
        { name: "periodStart", label: "Mulai", kind: "date", required: true, value: row?.periodStart },
        { name: "periodEnd", label: "Sampai", kind: "date", required: true, value: row?.periodEnd },
        { name: "targetAmount", label: "Target", kind: "decimal", required: true, value: row?.targetAmount },
        { name: "commissionPercent", label: "Komisi (%)", required: true, value: row ? formatDecimal(row.commissionPercent) : "" },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const body = { ...values, commissionPercent: String(values.commissionPercent).replace(",", "."), version: row?.version };
        await post(row ? `/crm/targets/${encodeURIComponent(row.id)}` : "/crm/targets", body, row ? "PUT" : "POST");
        setForm(null);
        setRevision((x) => x + 1);
      }}
    />}
  </>;
}
