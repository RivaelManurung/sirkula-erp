"use client";

import { useState, useCallback } from "react";
import { CircleAlert, FileMinus, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { writeoffStatusLabels } from "@/lib/asset-budget-labels";
import { accountOptions, post, text, useList, useOptions, type Row } from "./common";
import { Toast } from "@/components/toast";

export function BadDebtWriteoffsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const { rows, problem, setProblem, reload } = useList("/bad-debt-writeoffs");
  const invoices = useOptions("/sales-invoices?status=posted");
  const accounts = useOptions("/accounts");
  const [form, setForm] = useState<"create" | Row | null>(null);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const can = (action: string) => has(user, [`invoices_payments:${action}`, `accounting:${action}`]);
  const done = (message: string) => { setForm(null); setNotice(message); reload(); };
  async function run(row: Row, action: "approve" | "post", message: string) {
    try {
      await post(`/bad-debt-writeoffs/${encodeURIComponent(row.id)}/${action}`, { version: row.version });
      done(message);
    } catch (e) {
      setProblem((e as Error).message);
    }
  }
  const open = invoices.filter((i) => /^[^-]*[1-9]/.test(String(i.outstandingAmount ?? "")));

  return <>
    <PageHeader title={screen.title}>
      {can("create") && <button type="button" className="button primary" onClick={() => setForm("create")}><Plus size={15} /> Ajukan penghapusan</button>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat penghapusan piutang…" />
      : rows.length === 0 ? <EmptyState icon={FileMinus} title="Belum ada penghapusan piutang" description="Harus disetujui orang lain sebelum bisa diposting." />
        : <DataTable rows={rows} title="Penghapusan piutang" columns={[
          { key: "number", label: "Nomor", render: (r) => text(r.number) },
          { key: "postingDate", label: "Tanggal", render: (r) => text(r.postingDate) },
          { key: "customerName", label: "Pelanggan", render: (r) => text(r.customerName) },
          { key: "invoiceNumber", label: "Faktur", render: (r) => text(r.invoiceNumber) },
          { key: "branchName", label: "Cabang", render: (r) => text(r.branchName) },
          { key: "amount", label: "Nilai", numeric: true, render: (r) => formatDecimal(String(r.amount)) },
          { key: "reason", label: "Alasan", render: (r) => text(r.reason) },
          { key: "status", label: "Status", render: (r) => <Status tone={writeoffStatusLabels[String(r.status)]?.tone}>{writeoffStatusLabels[String(r.status)]?.label ?? text(r.status)}</Status> },
          { key: "actions", label: "Aksi", render: (r) => <div className="header-actions">
            {can("approve") && r.status === "draft" && r.createdBy !== user.id && <button type="button" className="button" onClick={() => run(r, "approve", "Disetujui.")}>Setujui</button>}
            {can("post") && r.status === "approved" && <button type="button" className="button primary" onClick={() => run(r, "post", "Diposting.")}>Posting</button>}
            {can("cancel") && r.status !== "cancelled" && <button type="button" className="button" onClick={() => setForm(r)}>Batalkan</button>}
          </div> },
        ]} />}

    {form === "create" && <DocumentForm title="Ajukan penghapusan piutang" submitLabel="Simpan draf"
      fields={[
        { name: "salesInvoiceId", label: "Faktur", kind: "select", required: true,
          options: open.map((i) => ({ value: i.id, label: `${text(i.docNumber)} · ${text(i.customerName)} (sisa ${formatDecimal(String(i.outstandingAmount))})` })) },
        { name: "postingDate", label: "Tanggal", kind: "date", required: true },
        { name: "amount", label: "Nilai dihapus", kind: "decimal", hint: "Kosongkan untuk seluruh sisa faktur." },
        { name: "expenseAccountId", label: "Akun beban", kind: "select", options: accountOptions(accounts, (a) => a.rootType === "expense"), hint: "Kosongkan untuk akun pemetaan bawaan." },
        { name: "reason", label: "Alasan", kind: "textarea", required: true },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => { await post("/bad-debt-writeoffs", values); done("Draf penghapusan dibuat."); }} />}

    {form && typeof form === "object" && <DocumentForm title={`Batalkan ${text(form.number)}`} submitLabel="Batalkan dokumen"
      fields={[{ name: "reason", label: "Alasan pembatalan", kind: "textarea", required: true }]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        await post(`/bad-debt-writeoffs/${encodeURIComponent(form.id)}/cancel`, { version: form.version, reason: values.reason });
        done("Dibatalkan.");
      }} />}
  </>;
}
