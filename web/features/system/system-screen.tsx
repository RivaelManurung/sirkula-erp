"use client";

import { useSearchParams } from "next/navigation";
import type { ReactNode } from "react";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { StructuredValue } from "@/components/structured-value";
import { Status } from "@/components/table";
import { ScreenTabs } from "@/features/admin";
import { has } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { settings } from "@/lib/navigation";
import { choices, dateColumn, idPath, pairs, statusColumn } from "@/lib/screen-fields";
import { useActorName } from "@/lib/use-actor-name";

const system = settings.find((item) => item.path === "/settings/system")!;
const backupStatuses = { success: "Berhasil", completed: "Selesai", failed: "Gagal" };
const offsiteStatuses = { synced: "Tersalin", failed: "Gagal menyalin", belum_dikonfigurasi: "Belum dikonfigurasi" };
const jobStatuses = { queued: "Dalam antrean", running: "Berjalan", completed: "Selesai", failed: "Gagal" };
const queueLabels: Record<string, string> = { invariant_check: "Pemeriksaan invariant", backup_run: "Pembuatan cadangan" };
const configCategories: Record<string, string> = { tax: "Pajak", compliance: "Kepatuhan" };
const configLabels: Record<string, string> = {
  rate_percent: "Tarif (%)",
  dpp_numerator: "Pembilang DPP",
  dpp_denominator: "Penyebut DPP",
  incident_notify_hours: "Batas notifikasi insiden (jam)",
  years: "Masa retensi (tahun)",
};

function configValue(value: unknown) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return value;
  return Object.fromEntries(Object.entries(value).map(([key, data]) => [
    configLabels[key] ?? key,
    data === "belum_diverifikasi" ? "Belum diverifikasi" :
      key === "rate_percent" && typeof data === "string" ? formatDecimal(data)
        : key === "version" && data === "draft-unverified" ? "Draf belum diverifikasi" : data,
  ]));
}

type InvariantCheck = { id: string; ok: boolean; detail: string };

function isInvariantCheck(value: unknown): value is InvariantCheck {
  if (typeof value !== "object" || value === null) return false;
  const check = value as Partial<InvariantCheck>;
  return typeof check.id === "string" && typeof check.ok === "boolean" && typeof check.detail === "string";
}

function invariantRows(data: unknown) {
  if (!Array.isArray(data) || !data.every(isInvariantCheck)) return undefined;
  return data;
}

function JobError({ message }: { message: string }) {
  const prefix = "Pelanggaran invariant terdeteksi: ";
  if (!message.startsWith(prefix)) return message || "—";
  let checks: InvariantCheck[] | undefined;
  try {
    checks = invariantRows(JSON.parse(message.slice(prefix.length)));
  } catch {
    return "Rincian pelanggaran invariant tidak dapat dibaca.";
  }
  if (!checks?.length) return "Pelanggaran invariant terdeteksi.";
  return <ul className="plain-list">{checks.map((check) => (
    <li key={check.id}><strong>{check.id}</strong> · {check.ok ? "Lulus" : "Gagal"}. {check.detail}</li>
  ))}</ul>;
}

export function SystemScreen() {
  const user = useSession();
  const canView = has(user, "admin_settings:view");
  const tabs = [
    ...(canView ? [
      { value: "konfigurasi", label: "Konfigurasi" },
      { value: "cadangan", label: "Cadangan" },
      { value: "job", label: "Antrean job" },
    ] : []),
    { value: "invariant", label: "Pemeriksaan invariant" },
  ];
  const requested = useSearchParams().get("bagian");
  const active = tabs.find((tab) => tab.value === requested)?.value ?? tabs[0].value;
  const toolbar = <ScreenTabs path={system.path} tabs={tabs} active={active} />;
  switch (active) {
    case "cadangan": return <Backups toolbar={toolbar} />;
    case "job": return <Jobs toolbar={toolbar} />;
    case "invariant": return <InvariantReport toolbar={toolbar} />;
    default: return <Configuration toolbar={toolbar} />;
  }
}

type TabProps = { toolbar: ReactNode };

function Backups({ toolbar }: TabProps) {
  const user = useSession();
  const actorName = useActorName();
  const columns = [
    ...pairs({ fileName: "Berkas" }),
    { key: "sizeBytes", label: "Ukuran (byte)", numeric: true, render: (row: Row) => formatDecimal(str(row, "sizeBytes")) || "—" },
    statusColumn("offsiteStatus", "Salinan luar server", offsiteStatuses, ["synced"], ["failed"], ["belum_dikonfigurasi"]),
    dateColumn("createdAt", "Dibuat (WIB)", true),
    statusColumn("status", "Status", backupStatuses, ["success", "completed"], ["failed"]),
  ];
  return <ResourceList screen={system} config={{
    endpoint: "/system/backups", item: "Cadangan", columns, toolbar,
    details: [
      ...columns,
      { key: "createdBy", label: "Dibuat oleh", render: (row) => actorName(row.createdBy) },
      ...pairs({ encrypted: "Terenkripsi", sha256: "SHA-256", error: "Galat" }),
      { key: "restoreTestOk", label: "Hasil uji pemulihan", render: (row) =>
        row.restoreTestOk === null || row.restoreTestOk === undefined ? "Belum diuji" :
          <Status tone={row.restoreTestOk === true ? "good" : "bad"}>{row.restoreTestOk === true ? "Lulus" : "Gagal"}</Status>,
      },
      dateColumn("restoreTestedAt", "Uji pemulihan (WIB)", true),
    ],
    filters: [
      { key: "fileName", label: "Cari berkas" },
      { key: "status", label: "Semua status", options: choices(backupStatuses) },
      { key: "offsiteStatus", label: "Semua status salinan luar server", options: choices(offsiteStatuses) },
    ],
    createLabel: "Buat cadangan",
    create: has(user, ["admin_settings:create", "admin_settings:post"]) ? () => ({
      title: "Buat cadangan", path: "/system/backups", label: "Buat cadangan", fields: [],
      description: "Server akan membuat cadangan terenkripsi dan mencatat hasilnya.",
    }) : undefined,
  }} />;
}

function Jobs({ toolbar }: TabProps) {
  const user = useSession();
  const actorName = useActorName();
  const canEdit = has(user, "admin_settings:create");
  const columns = [
    { key: "queue", label: "Antrean", render: (row: Row) => queueLabels[str(row, "queue")] ?? str(row, "queue") },
    ...pairs({ attempts: "Percobaan" }),
    statusColumn("status", "Status", jobStatuses, ["completed"], ["failed"], ["running"]),
    dateColumn("updatedAt", "Terakhir diperbarui (WIB)", true),
  ];
  return <ResourceList screen={system} config={{
    endpoint: "/system/jobs", item: "Job", columns, toolbar,
    details: [
      ...columns,
      ...pairs({ maxAttempts: "Batas percobaan" }),
      { key: "lastError", label: "Galat terakhir", render: (row) => <JobError message={str(row, "lastError")} /> },
      dateColumn("createdAt", "Dibuat (WIB)", true),
      { key: "createdBy", label: "Dibuat oleh", render: (row) => actorName(row.createdBy) },
    ],
    filters: [
      { key: "queue", label: "Semua antrean", options: choices(queueLabels) },
      { key: "status", label: "Semua status", options: choices(jobStatuses) },
    ],
    createLabel: "Antrekan pemeriksaan",
    create: canEdit ? () => ({
      title: "Antrekan pemeriksaan invariant", path: "/system/jobs/invariant-check", label: "Antrekan", fields: [],
    }) : undefined,
    actions: (row) => canEdit && row.status === "failed" ? [{
      label: "Jadwalkan ulang", edit: () => ({
        title: "Jadwalkan ulang job", path: `${idPath("/system/jobs", row)}/retry`, label: "Jadwalkan ulang", fields: [],
        description: row.queue === "backup_run" ? "Pembuatan cadangan akan dijalankan kembali di latar belakang."
          : row.queue === "invariant_check" ? "Pemeriksaan invariant akan dijalankan kembali di latar belakang."
          : "Job akan dijalankan kembali di latar belakang.",
      }),
    }] : [],
  }} />;
}

function InvariantReport({ toolbar }: TabProps) {
  return <ResourceList screen={system} config={{
    endpoint: "/system/invariants", item: "Hasil pemeriksaan", toolbar,
    read: (result) => {
      const rows = invariantRows((result as { checks?: unknown } | null)?.checks);
      if (!rows) throw new Error("Hasil pemeriksaan tidak dapat dibaca.");
      return { rows };
    },
    columns: [
      ...pairs({ id: "Pemeriksaan", detail: "Hasil" }),
      statusColumn("ok", "Status", { true: "Lulus", false: "Gagal" }, ["true"], ["false"]),
    ],
    filters: [{ key: "ok", label: "Semua hasil", options: choices({ true: "Lulus", false: "Gagal" }) }],
  }} />;
}

function Configuration({ toolbar }: TabProps) {
  const columns = [
    ...pairs({ label: "Parameter" }),
    { key: "category", label: "Kategori", render: (row: Row) => configCategories[str(row, "category")] ?? str(row, "category") },
    { key: "value", label: "Nilai", render: (row: Row) => <StructuredValue value={configValue(row.value)} /> },
    dateColumn("effectiveFrom", "Berlaku sejak"),
    statusColumn("verified", "Verifikasi", { true: "Terverifikasi", false: "Belum diverifikasi" }, ["true"], [], ["false"]),
  ];
  return <ResourceList screen={system} config={{
    endpoint: "/system/config", item: "Parameter", toolbar, columns,
    details: [
      ...columns,
      dateColumn("effectiveTo", "Berlaku hingga"),
      ...pairs({ key: "Kode", legalBasis: "Dasar hukum", note: "Catatan" }),
    ],
    filters: [
      { key: "label", label: "Cari parameter" },
      { key: "category", label: "Semua kategori", options: choices(configCategories) },
      { key: "verified", label: "Status verifikasi", options: choices({ true: "Terverifikasi", false: "Belum diverifikasi" }) },
    ],
  }} />;
}
