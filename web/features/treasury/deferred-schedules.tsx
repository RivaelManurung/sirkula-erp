"use client";

import { useState, useCallback } from "react";
import { CalendarRange, CircleAlert, Play, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { deferredKindLabels } from "@/lib/asset-budget-labels";
import { accountOptions, named, periodField, post, text, useList, useOptions } from "./common";
import { Toast } from "@/components/toast";

const statuses: Record<string, { label: string; tone?: "good" | "bad" }> = {
  active: { label: "Berjalan" }, completed: { label: "Selesai", tone: "good" }, cancelled: { label: "Dibatalkan", tone: "bad" },
};

export function DeferredSchedulesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const { rows, problem, reload } = useList("/deferred-schedules");
  const branches = useOptions("/branches");
  const accounts = useOptions("/accounts");
  const [form, setForm] = useState<"create" | "recognize" | null>(null);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const done = (message: string) => { setForm(null); setNotice(message); reload(); };

  return <>
    <PageHeader title={screen.title}>
      {has(user, "accounting:post") && <button type="button" className="button" onClick={() => setForm("recognize")}><Play size={15} /> Akui periode</button>}
      {has(user, "accounting:create") && <button type="button" className="button primary" onClick={() => setForm("create")}><Plus size={15} /> Tambah jadwal</button>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat jadwal…" />
      : rows.length === 0 ? <EmptyState icon={CalendarRange} title="Belum ada jadwal" description="Pendapatan atau beban yang diakui bertahap sesuai periode layanan." />
        : <DataTable listTools rows={rows} title="Pendapatan dan beban ditangguhkan" columns={[
          { key: "name", label: "Nama", render: (r) => text(r.name) },
          { key: "kind", label: "Jenis", render: (r) => deferredKindLabels[String(r.kind)] ?? text(r.kind) },
          { key: "branchName", label: "Cabang", render: (r) => text(r.branchName) },
          { key: "startDate", label: "Mulai", nowrap: true, render: (r) => text(r.startDate) },
          { key: "endDate", label: "Selesai", nowrap: true, render: (r) => text(r.endDate) },
          { key: "totalAmount", label: "Total", numeric: true, render: (r) => formatDecimal(String(r.totalAmount)) },
          { key: "recognizedAmount", label: "Sudah diakui", numeric: true, render: (r) => formatDecimal(String(r.recognizedAmount)) },
          { key: "remainingAmount", label: "Sisa", numeric: true, render: (r) => formatDecimal(String(r.remainingAmount)) },
          { key: "status", label: "Status", render: (r) => <Status tone={statuses[String(r.status)]?.tone}>{statuses[String(r.status)]?.label ?? text(r.status)}</Status> },
        ]} />}

    {form === "create" && <DocumentForm title="Tambah jadwal ditangguhkan" description="Dibagi rata per bulan kalender dari tanggal mulai sampai akhir."
      fields={[
        { name: "name", label: "Nama", required: true },
        { name: "kind", label: "Jenis", kind: "select", required: true, value: "revenue", options: Object.entries(deferredKindLabels).map(([value, label]) => ({ value, label })) },
        { name: "branchId", label: "Cabang", kind: "select", required: true, options: named(branches) },
        { name: "totalAmount", label: "Total nilai", kind: "decimal", required: true },
        { name: "startDate", label: "Mulai layanan", kind: "date", required: true },
        { name: "endDate", label: "Akhir layanan", kind: "date", required: true },
        { name: "deferredAccountId", label: "Akun ditangguhkan", kind: "select", required: true, options: accountOptions(accounts) },
        { name: "targetAccountId", label: "Akun pendapatan atau beban", kind: "select", required: true, options: accountOptions(accounts) },
        { name: "notes", label: "Catatan", kind: "textarea" },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => { await post("/deferred-schedules", values); done("Jadwal disimpan."); }} />}

    {form === "recognize" && <DocumentForm title="Akui periode" description="Menghasilkan draft jurnal, sekali per jadwal dan periode." submitLabel="Jalankan"
      fields={[
        periodField,
        { name: "branchId", label: "Cabang", kind: "select", options: named(branches), hint: "Kosongkan untuk semua cabang Anda." },
        { name: "postingDate", label: "Tanggal jurnal", kind: "date", hint: "Kosongkan untuk akhir periode." },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const result = await api<{ data: unknown[] }>("/deferred-schedules/recognize", { method: "POST", body: JSON.stringify(values) });
        done(`${result.data.length} draft jurnal dibuat.`);
      }} />}
  </>;
}
