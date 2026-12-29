"use client";

import { useSearchParams } from "next/navigation";
import type { ReactNode } from "react";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { StructuredValue } from "@/components/structured-value";
import { Status } from "@/components/table";
import { ScreenTabs } from "@/features/admin";
import { has } from "@/lib/api";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { showDate } from "@/lib/business-date";
import { settings } from "@/lib/navigation";
import { choices, dateColumn, idPath, pairs, statusColumn } from "@/lib/screen-fields";
import { useActorName } from "@/lib/use-actor-name";

const system = settings.find((item) => item.path === "/settings/system")!;
const backupStatuses = { success: "Berhasil", completed: "Selesai", failed: "Gagal" };
const offsiteStatuses = { synced: "Tersalin", failed: "Gagal menyalin", belum_dikonfigurasi: "Belum dikonfigurasi" };
const jobStatuses = { queued: "Dalam antrean", running: "Berjalan", completed: "Selesai", failed: "Gagal" };
const queueLabels: Record<string, string> = { invariant_check: "Pemeriksaan konsistensi", backup_run: "Pembuatan cadangan" };
const configCategories: Record<string, string> = {
  tax: "Pajak", compliance: "Kepatuhan", assets: "Aset", accounting: "Akuntansi", payroll: "Penggajian",
  pos: "Kasir (POS)", inventory: "Persediaan", general: "Umum", finance: "Keuangan", sales: "Penjualan", purchasing: "Pembelian",
};
const configLabels: Record<string, string> = {
  rate_percent: "Tarif (%)",
  ratepercent: "Tarif (%)",
  effective_date: "Berlaku sejak",
  effectivedate: "Berlaku sejak",
  duty_amount: "Bea meterai",
  dutyamount: "Bea meterai",
  decimals: "Jumlah desimal",
  decimal_separator: "Pemisah desimal",
  decimalseparator: "Pemisah desimal",
  thousands_separator: "Pemisah ribuan",
  thousandsseparator: "Pemisah ribuan",
  receipt_width: "Lebar struk",
  receiptwidth: "Lebar struk",
  edc_mdr_percent: "MDR EDC (%)",
  edcmdrpercent: "MDR EDC (%)",
  non_depreciable: "Tidak disusutkan",
  nondepreciable: "Tidak disusutkan",
  dpp_numerator: "Pembilang DPP",
  dpp_denominator: "Penyebut DPP",
  incident_notify_hours: "Batas notifikasi insiden (jam)",
  years: "Masa retensi (tahun)",
  threshold: "Ambang batas",
  threshold_amount: "Ambang nominal",
  thresholdamount: "Ambang nominal",
  exempt_threshold_op: "Batas bebas pajak (OP)",
  exemptthresholdop: "Batas bebas pajak (OP)",
  qris_mdr_percent: "MDR QRIS (%)",
  qrismdrpercent: "MDR QRIS (%)",
  max_discount_percent: "Maks. diskon (%)",
  maxdiscountpercent: "Maks. diskon (%)",
  db_rate: "Tarif saldo menurun",
  dbrate: "Tarif saldo menurun",
  sl_rate: "Tarif garis lurus",
  slrate: "Tarif garis lurus",
  amount: "Nominal",
  percent: "Persentase (%)",
  currency: "Mata uang",
  version: "Versi",
  note: "Catatan",
  pphdepositday: "Batas setor PPh (tanggal)",
  pphreportday: "Batas lapor SPT Masa PPh (tanggal)",
  efakturuploadday: "Batas unggah e-Faktur (tanggal)",
  ppnreportendofnextmonth: "Lapor PPN di akhir bulan berikutnya",
  eligiblesubjects: "Subjek yang berhak",
  kelompok1: "Kelompok 1",
  kelompok2: "Kelompok 2",
  kelompok3: "Kelompok 3",
  kelompok4: "Kelompok 4",
  bangunanpermanen: "Bangunan permanen",
  bangunannonpermanen: "Bangunan tidak permanen",
};

const configCodes: Record<string, string> = {
  orang_pribadi: "Orang pribadi", perseroan_perorangan: "Perseroan perorangan", koperasi: "Koperasi",
};

function configKeyLabel(key: string) {
  const normalized = key.replaceAll("_", "").toLowerCase();
  return configLabels[key] ?? configLabels[normalized]
    ?? key.replace(/([a-z0-9])([A-Z])/g, "$1 $2").replaceAll("_", " ").replace(/^./, (letter) => letter.toLocaleUpperCase("id"));
}

function configEntryValue(key: string, data: unknown): unknown {
  if (typeof data === "boolean") return data ? "Ya" : "Tidak";
  if (/rate$|percent/i.test(key) && typeof data === "string" && /^-?\d+(\.\d+)?$/.test(data)) return formatQty(data);
  if (typeof data === "number") return formatDecimal(String(data));
  if (Array.isArray(data)) return data.map((item) => typeof item === "string" ? configCodes[item] ?? item : item);
  if (data === "belum_diverifikasi") return "Belum diverifikasi";
  if (key === "version" && data === "draft-unverified") return "Draf belum diverifikasi";
  if (typeof data === "string") {
    if (/^\d{4}-\d{2}-\d{2}$/.test(data)) return showDate(data);
    if (/^-?\d+\.\d+$/.test(data)) return formatDecimal(data);
    if (/^-?\d+\.\d+\/-?\d+\.\d+$/.test(data)) return data.split("/").map(formatDecimal).join(" / ");
  }
  return data;
}

function configValue(value: unknown): unknown {
  if (!value || typeof value !== "object" || Array.isArray(value)) return value;
  // "years" dipakai dua arti: masa manfaat aset (ada tarifnya) dan masa retensi data.
  const asset = "slRate" in value;
  return Object.fromEntries(Object.entries(value).map(([key, data]) => [
    asset && key === "years" ? "Masa manfaat (tahun)" : configKeyLabel(key),
    data && typeof data === "object" && !Array.isArray(data) ? configValue(data) : configEntryValue(key, data),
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
      { value: "job", label: "Antrean tugas" },
    ] : []),
    { value: "invariant", label: "Pemeriksaan konsistensi" },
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
      title: "Antrekan pemeriksaan konsistensi", path: "/system/jobs/invariant-check", label: "Antrekan", fields: [],
    }) : undefined,
    actions: (row) => canEdit && row.status === "failed" ? [{
      label: "Jadwalkan ulang", edit: () => ({
        title: "Jadwalkan ulang job", path: `${idPath("/system/jobs", row)}/retry`, label: "Jadwalkan ulang", fields: [],
        description: row.queue === "backup_run" ? "Pembuatan cadangan akan dijalankan kembali di latar belakang."
          : row.queue === "invariant_check" ? "Pemeriksaan konsistensi akan dijalankan kembali di latar belakang."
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
    { key: "value", label: "Nilai", render: (row: Row) => {
      const value = configValue(row.value);
      if (!value || typeof value !== "object" || Array.isArray(value)) return String(value ?? "—");
      const entries = Object.entries(value);
      const summary = entries.flatMap(([label, entry]) => entry != null && typeof entry !== "object" ? [`${label} ${String(entry)}`] : []).slice(0, 3);
      return summary.length && entries.length <= 3 ? summary.join(" · ") : "Lihat rincian";
    } },
    dateColumn("effectiveFrom", "Berlaku sejak"),
    statusColumn("verified", "Verifikasi", { true: "Terverifikasi", false: "Belum diverifikasi" }, ["true"], [], ["false"]),
  ];
  return <ResourceList screen={system} config={{
    endpoint: "/system/config", item: "Parameter", toolbar, columns,
    details: [
      ...columns.map((column) => column.key === "value" ? { ...column, render: (row: Row) => <StructuredValue value={configValue(row.value)} /> } : column),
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
