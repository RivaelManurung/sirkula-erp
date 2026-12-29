"use client";

import { useState, useCallback } from "react";
import { CalendarClock, CircleAlert, Play, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { recurringFrequencyLabels, recurringKindLabels } from "@/lib/asset-budget-labels";
import { accountOptions, named, post, text, useList, useOptions, type Row } from "./common";
import { Toast } from "@/components/toast";

const frequencies = Object.entries(recurringFrequencyLabels).map(([value, label]) => ({ value, label }));

export function RecurringJournalsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const { rows, problem, reload } = useList("/recurring-journals");
  const branches = useOptions("/branches");
  const accounts = useOptions("/accounts");
  const [form, setForm] = useState<"create" | "run" | Row | null>(null);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "accounting:create");
  const done = (message: string) => { setForm(null); setNotice(message); reload(); };

  return <>
    <PageHeader title={screen.title}>
      {has(user, "accounting:post") && <button type="button" className="button" onClick={() => setForm("run")}><Play size={15} /> Jalankan jadwal</button>}
      {canCreate && <button type="button" className="button primary" onClick={() => setForm("create")}><Plus size={15} /> Tambah template</button>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat jurnal berulang…" />
      : rows.length === 0 ? <EmptyState icon={CalendarClock} title="Belum ada jurnal berulang" description="Template menghasilkan draft jurnal per periode." />
        : <DataTable listTools rows={rows} title="Jurnal berulang dan akrual" columns={[
          { key: "name", label: "Nama", render: (r) => text(r.name) },
          { key: "kind", label: "Jenis", render: (r) => recurringKindLabels[String(r.kind)] ?? text(r.kind) },
          { key: "frequency", label: "Frekuensi", render: (r) => recurringFrequencyLabels[String(r.frequency)] ?? text(r.frequency) },
          { key: "branchName", label: "Cabang", render: (r) => text(r.branchName) },
          { key: "nextRunDate", label: "Jadwal berikutnya", render: (r) => text(r.nextRunDate) },
          { key: "endDate", label: "Berakhir", render: (r) => text(r.endDate) },
          { key: "totalAmount", label: "Nominal", numeric: true, render: (r) => formatDecimal(String(r.totalAmount)) },
          { key: "active", label: "Status", render: (r) => r.active === false ? <Status>Nonaktif</Status> : <Status tone="good">Aktif</Status> },
          { key: "actions", label: "Aksi", render: (r) => canCreate ? <button type="button" className="button" onClick={() => setForm(r)}>Ubah</button> : "—" },
        ]} />}

    {form === "create" && <DocumentForm title="Tambah template jurnal" description="Setiap jalan menghasilkan draft jurnal yang diposting di Jurnal Umum."
      fields={[
        { name: "name", label: "Nama template", required: true },
        { name: "branchId", label: "Cabang", kind: "select", required: true, options: named(branches) },
        { name: "kind", label: "Jenis", kind: "select", required: true, value: "recurring", options: Object.entries(recurringKindLabels).map(([value, label]) => ({ value, label })) },
        { name: "frequency", label: "Frekuensi", kind: "select", required: true, value: "monthly", options: frequencies },
        { name: "nextRunDate", label: "Jadwal pertama", kind: "date", required: true },
        { name: "endDate", label: "Tanggal berakhir", kind: "date" },
        { name: "debitAccountId", label: "Akun debit", kind: "select", required: true, options: accountOptions(accounts) },
        { name: "creditAccountId", label: "Akun kredit", kind: "select", required: true, options: accountOptions(accounts) },
        { name: "amount", label: "Nominal", kind: "decimal", required: true },
        { name: "description", label: "Keterangan", kind: "textarea" },
      ]}
      onClose={() => setForm(null)}
      onSave={async ({ debitAccountId, creditAccountId, amount, ...values }) => {
        await post("/recurring-journals", { ...values, lines: [
          { accountId: debitAccountId, debit: amount, credit: "0.00" },
          { accountId: creditAccountId, debit: "0.00", credit: amount },
        ] });
        done("Template disimpan.");
      }} />}

    {form === "run" && <DocumentForm title="Jalankan jurnal berulang" description="Aman dijalankan ulang: tiap periode hanya dibuat sekali." submitLabel="Jalankan"
      fields={[
        { name: "branchId", label: "Cabang", kind: "select", options: named(branches), hint: "Kosongkan untuk semua cabang Anda." },
        { name: "asOfDate", label: "Sampai tanggal", kind: "date", required: true },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const result = await api<{ data: unknown[] }>("/recurring-journals/run", { method: "POST", body: JSON.stringify(values) });
        done(`${result.data.length} draft jurnal dibuat.`);
      }} />}

    {form && typeof form === "object" && <DocumentForm title={`Ubah ${text(form.name)}`}
      fields={[
        { name: "name", label: "Nama template", required: true, value: String(form.name) },
        { name: "frequency", label: "Frekuensi", kind: "select", required: true, value: String(form.frequency), options: frequencies },
        { name: "nextRunDate", label: "Jadwal berikutnya", kind: "date", required: true, value: String(form.nextRunDate) },
        { name: "endDate", label: "Tanggal berakhir", kind: "date", value: String(form.endDate ?? "") },
        { name: "active", label: "Aktif", kind: "check", value: form.active !== false },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => { await post(`/recurring-journals/${encodeURIComponent(form.id)}`, values, "PUT"); done("Template diperbarui."); }} />}
  </>;
}
