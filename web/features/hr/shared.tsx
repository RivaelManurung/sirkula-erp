"use client";

import { showDate, today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Inbox, ShieldAlert, type LucideIcon } from "lucide-react";
import { DocumentForm, type Field } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status, type Column } from "@/components/table";
import { api, has, type SessionUser } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { parseIdrQty } from "@/lib/decimal";
import { Toast } from "@/components/toast";

export type Row = { id: string };
export type Employee = {
  id: string; employeeNumber: string; fullName: string; branchId: string; branchName: string;
  departmentId: string; departmentName: string; position: string; managerId: string; managerName: string;
  joinDate: string; endDate: string; active: boolean; ptkpStatus: string; workDaysPerWeek: number;
  shortestWeekday: number; userEmail: string; version: number;
  sensitive?: { nik: string; npwp: string; bankName: string; bankAccount: string; bankHolder: string; religion: string };
};

export type FormState = {
  title: string; fields: Field[]; description?: string; submitLabel?: string;
  save: (values: Record<string, unknown>) => Promise<string>;
};

export { showDate };
export const todayIso = today;
export const religionOptions = ["Islam", "Kristen", "Katolik", "Hindu", "Buddha", "Konghucu", "Kepercayaan"]
  .map((label) => ({ value: label.toLocaleLowerCase("id"), label }));
export const text = (value: unknown) => String(value ?? "").trim();

export const post = <T = unknown,>(path: string, body?: unknown, method = "POST") =>
  api<{ data: T }>(path, { method, body: body === undefined ? undefined : JSON.stringify(body) }).then((r) => r.data);

/** Angka desimal gaya Indonesia menjadi string desimal API. */
export function decimalValue(raw: unknown, label: string): string {
  const negative = text(raw).startsWith("-");
  const value = parseIdrQty(text(raw).replace(/^-/, ""), 2);
  if (value === null) throw new Error(`${label} tidak valid.`);
  return negative ? `-${value}` : value;
}

const labels: Record<string, [string, ("good" | "bad" | "warn")?]> = {
  pending: ["Menunggu", "warn"], approved: ["Disetujui", "good"], rejected: ["Ditolak", "bad"], cancelled: ["Dibatalkan", "bad"],
  locked: ["Terkunci", "warn"], open: ["Terbuka", "good"],
};
export function StatusText({ value }: { value: string }) {
  const [label, tone] = labels[value] ?? [value];
  return <Status tone={tone}>{label}</Status>;
}

export function useList<T>(path: string | null, revision: number) {
  const [rows, setRows] = useState<T[]>();
  const [problem, setProblem] = useState("");
  useEffect(() => {
    if (!path) return;
    let live = true;
    setRows(undefined);
    api<{ data: T[] }>(path)
      .then((r) => { if (live) { setRows(r.data ?? []); setProblem(""); } })
      .catch((e: Error) => { if (live) { setRows([]); setProblem(e.message); } });
    return () => { live = false; };
  }, [path, revision]);
  return { rows, problem };
}

export function Table<T extends Row>({ list, title, columns, icon = Inbox, hint }: {
  list: { rows?: T[]; problem: string }; title: string; columns: Column<T>[]; icon?: LucideIcon; hint?: string;
}) {
  if (list.problem) return <div className="form-message" role="alert"><p>{list.problem}</p></div>;
  if (!list.rows) return <EmptyState icon={CircleAlert} title="Memuat…" />;
  if (!list.rows.length) return <EmptyState icon={icon} title={`Belum ada data ${title.toLowerCase()}`} description={hint} />;
  // Cabang disaring lewat BranchFilter, bukan saringan cepat.
  return <DataTable listTools quickExclude={["Cabang"]} rows={list.rows} title={title} columns={columns.map((column) => column.key === "status" ? {
    ...column, exportText: (row) => labels[String((row as Record<string, unknown>).status)]?.[0],
  } : column)} />;
}

/** State bersama layar SDM: formulir aktif, pesan, dan penanda muat ulang. */
export function useHr(path: string) {
  const user = useSession();
  const screen = screens.find((item) => item.path === path);
  const [form, setForm] = useState<FormState | null>(null);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [problem, setProblem] = useState("");
  const [revision, setRevision] = useState(0);
  const reload = () => setRevision((x) => x + 1);
  // Aksi langsung tanpa formulir.
  async function run(action: () => Promise<unknown>, message: string) {
    setProblem(""); setNotice("");
    try { await action(); setNotice(message); reload(); } catch (e) { setProblem((e as Error).message); }
  }
  // Membuka formulir yang datanya harus diambil dulu.
  async function open(build: () => Promise<FormState>) {
    setProblem(""); setNotice("");
    try { setForm(await build()); } catch (e) { setProblem((e as Error).message); }
  }
  // Hanya pengelola data karyawan; izin lihat saja (total jurnal) tidak cukup.
  const allowed = has(user, ["hr_payroll:create", "hr_payroll:approve", "hr_payroll:post"]);
  const can = (action: "create" | "post" | "approve" | "cancel") => has(user, `hr_payroll:${action}`);
  const canDecide = has(user, ["hr_payroll:approve", "hr_payroll:post"]);
  const messages = <>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {form && <DocumentForm key={form.title} title={form.title} description={form.description} fields={form.fields} submitLabel={form.submitLabel}
      onClose={() => setForm(null)}
      onSave={async (values) => { const message = await form.save(values); setForm(null); setNotice(message); reload(); }} />}
  </>;
  return { user, screen, allowed, can, canDecide, setForm, open, run, revision, messages };
}

export function Denied() {
  return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" description="Data karyawan hanya untuk pengelola SDM." />;
}

export function Header({ title, children }: { title: string; children?: React.ReactNode }) {
  return <PageHeader title={title}>{children}</PageHeader>;
}

export function Tabs<K extends string>({ tabs, value, onChange }: { tabs: [K, string][]; value: K; onChange: (key: K) => void }) {
  return <div className="tabs" role="tablist">
    {tabs.map(([key, label]) => <button key={key} type="button" role="tab" aria-selected={value === key} onClick={() => onChange(key)}>{label}</button>)}
  </div>;
}

export function BranchFilter({ user, value, onChange }: { user: SessionUser; value: string; onChange: (id: string) => void }) {
  return <Select aria-label="Cabang" value={value} onChange={(e) => onChange(e.target.value)}>
    <option value="">Semua cabang</option>
    {user.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
  </Select>;
}

export const employeeOptions = (rows: Employee[] | undefined) =>
  (rows ?? []).filter((e) => e.active).map((e) => ({ value: e.id, label: `${e.employeeNumber} · ${e.fullName}` }));
