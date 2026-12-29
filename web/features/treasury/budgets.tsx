"use client";

import { useState, useCallback } from "react";
import { BarChart3, CircleAlert, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm, type Field } from "@/components/document-form";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { budgetControlModeLabels } from "@/lib/asset-budget-labels";
import { accountOptions, named, post, text, useList, useOptions, type Row } from "./common";
import { Toast } from "@/components/toast";

const modes = [{ value: "warn", label: "Peringatan" }, { value: "block", label: "Blokir" }];

export function BudgetsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [year, setYear] = useState("");
  const [branch, setBranch] = useState("");
  const query = new URLSearchParams({ ...(year && { fiscalYearId: year }), ...(branch && { branchId: branch }) }).toString();
  const budgets = useList(`/budgets?${query}`);
  const actual = useList(`/budgets/vs-actual?${query}`);
  const years = useOptions("/fiscal-years");
  const branches = useOptions("/branches");
  const accounts = useOptions("/accounts");
  const departments = useOptions("/dimensions?kind=department");
  const projects = useOptions("/dimensions?kind=project");
  const [form, setForm] = useState<"create" | Row | null>(null);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "accounting:create");
  const actualByBudget = new Map((actual.rows ?? []).map((r) => [String(r.budgetId), r]));
  const amount = (row: Row, key: string) => {
    const value = (row.actual as Row | undefined)?.[key];
    return value === undefined ? "—" : formatDecimal(String(value));
  };
  const done = (message: string) => { setForm(null); setNotice(message); budgets.reload(); actual.reload(); };
  const editFields = (row?: Row): Field[] => [
    { name: "annualAmount", label: "Anggaran setahun", kind: "decimal", required: true, value: String(row?.annualAmount ?? "") },
    { name: "controlMode", label: "Kontrol", kind: "select", required: true, value: String(row?.controlMode ?? "warn"), options: modes,
      hint: "Blokir menolak posting yang melewati anggaran (akun beban atau aset)." },
    { name: "notes", label: "Catatan", kind: "textarea", value: String(row?.notes ?? "") },
  ];

  return <>
    <PageHeader title={screen.title}>
      {canCreate && <button type="button" className="button primary" onClick={() => setForm("create")}><Plus size={15} /> Tambah anggaran</button>}
    </PageHeader>
    <div className="filters">
      <label className="filter-field"><Select aria-label="Tahun buku" value={year} onChange={(e) => setYear(e.target.value)}>
        <option value="">Semua tahun buku</option>
        {years.map((y) => <option key={y.id} value={y.id}>{String(y.name)}</option>)}
      </Select></label>
      <label className="filter-field"><Select aria-label="Cabang" value={branch} onChange={(e) => setBranch(e.target.value)}>
        <option value="">Semua cabang</option>
        {branches.map((b) => <option key={b.id} value={b.id}>{String(b.name)}</option>)}
      </Select></label>
    </div>
    {(budgets.problem || actual.problem) && <div className="form-message" role="alert"><p>{budgets.problem || actual.problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!budgets.rows ? <EmptyState icon={CircleAlert} title="Memuat anggaran…" />
      : budgets.rows.length === 0 ? <EmptyState icon={BarChart3} title="Belum ada anggaran" description="Anggaran per akun, cabang, dan dimensi." />
        : <DataTable rows={budgets.rows.map((r) => ({ ...r, actual: actualByBudget.get(r.id) }) as Row)} title="Anggaran" columns={[
          { key: "accountName", label: "Akun", render: (r) => `${text(r.accountCode)} · ${text(r.accountName)}` },
          { key: "branchName", label: "Cabang", render: (r) => text(r.branchName) },
          { key: "fiscalYearName", label: "Tahun buku", render: (r) => text(r.fiscalYearName) },
          { key: "departmentName", label: "Departemen", detailOnly: true, render: (r) => text(r.departmentName) },
          { key: "projectName", label: "Proyek", detailOnly: true, render: (r) => text(r.projectName) },
          { key: "annualAmount", label: "Anggaran", numeric: true, render: (r) => formatDecimal(String(r.annualAmount)) },
          { key: "actualAmount", label: "Realisasi", numeric: true, render: (r) => amount(r, "actualAmount") },
          { key: "variance", label: "Selisih", numeric: true, render: (r) => amount(r, "variance") },
          { key: "status", label: "Status", render: (r) => {
            const status = (r.actual as Row | undefined)?.status;
            if (!status) return "—";
            return status === "ok" ? <Status tone="good">Aman</Status> : <Status tone={status === "block" ? "bad" : "warn"}>Terlampaui</Status>;
          } },
          { key: "controlMode", label: "Kontrol", detailOnly: true, render: (r) => <Status tone={budgetControlModeLabels[String(r.controlMode)]?.tone}>{budgetControlModeLabels[String(r.controlMode)]?.label ?? text(r.controlMode)}</Status> },
          { key: "actions", label: "Aksi", detailOnly: true, render: (r) => canCreate ? <button type="button" className="button primary" onClick={() => setForm(r)}>Ubah</button> : null },
        ]} />}

    {form === "create" && <DocumentForm title="Tambah anggaran"
      fields={[
        { name: "fiscalYearId", label: "Tahun buku", kind: "select", required: true, options: named(years) },
        { name: "branchId", label: "Cabang", kind: "select", options: named(branches), hint: "Kosongkan untuk semua cabang." },
        { name: "accountId", label: "Akun", kind: "select", required: true, options: accountOptions(accounts) },
        { name: "departmentId", label: "Departemen", kind: "select", options: named(departments) },
        { name: "projectId", label: "Proyek", kind: "select", options: named(projects) },
        ...editFields(),
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => { await post("/budgets", values); done("Anggaran disimpan."); }} />}

    {form && typeof form === "object" && <DocumentForm title="Ubah anggaran" fields={editFields(form)} onClose={() => setForm(null)}
      onSave={async (values) => { await post(`/budgets/${encodeURIComponent(form.id)}`, values, "PUT"); done("Anggaran diperbarui."); }} />}
  </>;
}
