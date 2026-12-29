"use client";

import { docLabel, docTypeLabels } from "@/features/workflow/labels";
import { validateTaxIds } from "@/lib/tax-id-fields";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Download } from "lucide-react";
import { api, has, type Named } from "@/lib/api";
import { settings } from "@/lib/navigation";
import { choices, dateColumn, field, idPath, ids, names, options, pairs, q, reason, statusColumn, withValues } from "@/lib/screen-fields";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { AccessSelection, RoleList } from "./roles";
import { RiskWarnings } from "./permission-display";
import type { Role, RoleCatalog } from "@/lib/rbac";
import { auditActionLabel, auditActions } from "@/lib/audit-actions";
import { AuditDetails, auditEntities, auditLabel } from "./audit";
import { useActorName } from "@/lib/use-actor-name";
import { useAll } from "@/lib/use-all";
import "./admin.css";

const bySetting = (path: string) => settings.find((item) => item.path === path)!;
const company = bySetting("/settings/company");
const users = bySetting("/settings/users");
const numbering = bySetting("/settings/numbering");
const audit = bySetting("/settings/audit");

export function CompanyScreen() {
  const user = useSession();
  const canEdit = has(user, "admin_settings:create");
  const taxCodes = (useAll(canEdit ? "/tax-codes" : null) ?? [])
    .filter((row) => row.taxKind === "ppn" && row.active !== false)
    .map((row) => ({ value: row.id, label: `${String(row.name ?? row.code)} (${row.priceInclusive ? "harga sudah termasuk pajak" : "pajak ditambahkan di atas harga"})` }));
  const fullProfile = canEdit || has(user, "admin_settings:view");
  const columns = pairs({ name: "Nama", legalName: "Nama badan usaha", baseCurrency: "Mata uang dasar" });
  const taxRegimes: Record<string, string> = {
    umum: "PPh Umum",
    final_umkm: "PPh Final UMKM",
    pp55: "PPh Final PP 55",
  };
  const taxRegimeLabel = (value: unknown) => taxRegimes[String(value ?? "").toLowerCase()] ?? String(value || "—");
  const companyFields = [
    field("name", "Nama", { required: true }), field("legalName", "Nama badan usaha", { required: true }),
    field("npwp", "NPWP"), field("isPkp", "Pengusaha Kena Pajak", { kind: "check" }),
    field("taxRegime", "Rezim PPh", { kind: "select", options: Object.entries(taxRegimes).map(([value, label]) => ({ value, label })) }),
    field("address", "Alamat", { kind: "textarea" }), field("phone", "Telepon"), field("email", "Email", { kind: "email" }),
    field("logoUrl", "URL logo"), field("letterhead", "Kop surat", { kind: "textarea" }),
    field("fiscalYearStartMonth", "Bulan awal tahun buku", { kind: "integer", min: 1, max: 12 }),
    // Selagi daftar kode pajak belum ada, isian ini disembunyikan agar pilihan tersimpan tidak ikut terhapus.
    ...(taxCodes.length ? [field("posTaxCodeId", "Kode pajak kasir (kosong = tanpa pajak)", { kind: "select", options: taxCodes })] : []),
    reason(),
  ];
  return <ResourceList screen={company} config={{
    endpoint: "/company", item: "Profil perusahaan", single: true, columns,
    details: fullProfile ? [...columns, ...pairs({
      npwp: "NPWP", isPkp: "PKP",
    }), { key: "taxRegime", label: "Rezim PPh", render: (row: Row) => taxRegimeLabel(row.taxRegime) }, ...pairs({
      address: "Alamat", phone: "Telepon", email: "Email",
      fiscalYearStartMonth: "Bulan awal tahun buku", logoUrl: "URL logo", letterhead: "Kop surat",
    }), dateColumn("updatedAt", "Terakhir diubah (WIB)", true)] : columns,
    actions: (row) => canEdit ? [{ label: "Ubah profil", edit: () => ({
      title: "Ubah profil perusahaan", path: "/company", method: "PUT", fields: withValues(companyFields, row), mapValues: validateTaxIds,
    }) }] : [],
  }} />;
}

export { BranchesScreen, BranchPage } from "./branches";

export function ScreenTabs({ path, tabs, active }: { path: string; tabs: { value: string; label: string }[]; active: string }) {
  return <nav className="tab-strip" aria-label="Bagian halaman">
    {tabs.map(({ value, label }) => <Link key={value} className="button outline"
      href={`${path}?bagian=${value}`} aria-current={active === value ? "page" : undefined}>{label}</Link>)}
  </nav>;
}

export function UsersScreen() {
  const user = useSession();
  const canEdit = has(user, "admin_settings:create");
  const canRevoke = canEdit || has(user, "admin_settings:cancel");
  const active = useSearchParams().get("bagian") === "peran" ? "peran" : "pengguna";
  const toolbar = <ScreenTabs path={users.path} active={active} tabs={[
    { value: "pengguna", label: "Pengguna" }, { value: "peran", label: "Peran" },
  ]} />;
  const accountStatuses = { active: "Aktif", inactive: "Nonaktif", locked: "Terkunci" };
  const columns = [
    ...pairs({ name: "Nama", email: "Email" }),
    { key: "roles", label: "Peran", render: (row: Row) => names(row.roles) },
    { key: "branches", label: "Cabang", render: (row: Row) => names(row.branches) },
    statusColumn("accountStatus", "Status", accountStatuses, ["active"], ["locked"], ["inactive"]),
  ];
  const isOwner = user.roles?.some((role) => role.code === "pemilik") === true;
  const protectedRole = (role: { code?: string }) => ["akuntan", "keuangan", "finance"].includes(role.code ?? "");
  function canManage(row: Row) {
    return canEdit && (isOwner || !Array.isArray(row.roles) || !row.roles.some(protectedRole));
  }
  async function passwordHint() {
    const { data } = await api<{ data: { passwordMinLength: number; passwordRequireUpper: boolean; passwordRequireDigit: boolean } }>("/settings");
    return [`Minimal ${data.passwordMinLength} karakter`, data.passwordRequireUpper && "wajib huruf kapital",
      data.passwordRequireDigit && "wajib angka"].filter(Boolean).join(", ") + ".";
  }
  async function accessFields(row?: Row) {
    const [roles, allowedBranches, catalog] = await Promise.all([
      api<{ data: Role[] | null }>("/roles"),
      has(user, "branches:view") ? api<{ data: Named[] | null }>("/branches").then(({ data }) => data ?? []) : Promise.resolve(user.branches),
      api<RoleCatalog>("/rbac/registry"),
    ]);
    const branchOptions = options(allowedBranches);
    const currentBranches = Array.isArray(row?.branches) ? row.branches as Named[] : [];
    for (const branch of currentBranches) {
      if (!branchOptions.some((option) => option.value === branch.id)) branchOptions.push(...options([branch]));
    }
    return [
      field("roleIds", "Peran", { kind: "multi", render: () =>
        <AccessSelection roles={(roles.data ?? []).filter((role) => isOwner || !protectedRole(role))} catalog={catalog} assigned={ids(row?.roles)} /> }),
      field("branchIds", "Cabang", { kind: "multi", options: branchOptions, value: ids(row?.branches) }),
      reason(!!row),
    ];
  }

  if (active === "peran") return <RoleList screen={users} toolbar={toolbar} canEdit={canEdit} />;

  return <ResourceList key="pengguna" screen={users} config={{
    endpoint: "/users", item: "Pengguna", columns, toolbar,
    read: (result) => {
      const { data } = result as { data: Row[] | null };
      const now = Date.now();
      return { rows: (data ?? []).map((row) => ({
        ...row, accountStatus: !row.active ? "inactive" : Date.parse(str(row, "lockedUntil")) > now ? "locked" : "active",
      })) };
    },
    details: [
      ...columns.filter((column) => column.key === "name" || column.key === "email").map((column) => ({ ...column, group: "Akun" })),
      ...columns.filter((column) => column.key === "roles" || column.key === "branches").map((column) => ({ ...column, group: "Akses" })),
      ...[dateColumn("lockedUntil", "Terkunci hingga (WIB)", true), ...pairs({ failedLoginAttempts: "Percobaan masuk gagal" })]
        .map((column) => ({ ...column, group: "Akun" })),
    ],
    detailAlert: (row) => <RiskWarnings pairs={row.riskyPairs} empty={false} />,
    filters: [q("Cari nama atau email"), { key: "accountStatus", label: "Semua status", options: choices(accountStatuses) }],
    searchKeys: ["name", "email"],
    create: canEdit ? async () => ({
      title: "Tambah pengguna", path: "/users", dialogSize: "default" as const, fields: [
        field("name", "Nama", { required: true }), field("email", "Email", { kind: "email", required: true }),
        field("password", "Kata sandi awal", { kind: "password", required: true, hint: await passwordHint() }), ...await accessFields(),
      ],
    }) : undefined,
    actions: (row) => {
      const path = idPath("/users", row);
      return [
        { label: "Lihat hak efektif", href: `/settings/effective-permissions?${new URLSearchParams({ user: row.id })}` },
        ...(canManage(row) ? [{ label: "Ubah akses", edit: async () => ({
          title: "Ubah akses pengguna", path: `${path}/access`, method: "PUT" as const, dialogSize: "default" as const,
          fields: [
            ...(row.id !== user.id ? [field("active", "Akun aktif", { kind: "check", value: row.active === true })] : []),
            ...await accessFields(row),
          ],
          extra: row.id === user.id ? { active: true } : undefined,
        }) }] : []),
        ...(canRevoke ? [{ label: "Cabut sesi", edit: () => ({
          title: "Cabut sesi pengguna", label: "Cabut sesi", path: `${path}/revoke-sessions`,
          description: "Semua sesi aktif pengguna ini akan berakhir.", fields: [reason()],
        }) }] : []),
        ...(canManage(row) ? [{ label: "Reset tanda tangan", edit: () => ({
          title: `Reset tanda tangan — ${str(row, "name")}`, label: "Reset tanda tangan", path: `${path}/signing/reset`,
          description: "Untuk ponsel yang hilang. Pengguna harus mengaktifkan ulang; tanda tangan lama tetap berlaku.", fields: [reason(true)],
        }) }] : []),
        ...(canEdit && (row.lockedUntil || Number.isInteger(row.failedLoginAttempts) && row.failedLoginAttempts !== 0) ? [{ label: "Buka kunci", edit: () => ({
          title: "Buka kunci pengguna", label: "Buka kunci", path: `${path}/unlock`, fields: [reason()],
        }) }] : []),
        ...(canManage(row) ? [{ label: "Reset sandi", edit: async () => ({
          title: `Reset sandi — ${str(row, "name")}`, label: "Reset sandi", path: `${path}/reset-password`,
          description: "Seluruh sesi aktif pengguna ini akan dicabut setelah kata sandi direset.",
          fields: [field("newPassword", "Kata sandi baru", { kind: "password", required: true, hint: await passwordHint() }), reason(true)],
        }) }] : []),
      ];
    },
  }} />;
}

export function NumberingScreen() {
  const user = useSession();
  const branchOptions = options(user.branches);
  const canEdit = has(user, "admin_settings:create");
  const docTypes = Object.entries(docTypeLabels).map(([value, label]) => ({ value: value.toUpperCase(), label }));
  const columns = [{ key: "docType", label: "Jenis dokumen", render: (row: Row) => docLabel(row.docType) }, ...pairs({ branchCode: "Cabang", period: "Periode", prefix: "Awalan" }),
    { key: "nextSeq", label: "Urutan berikutnya", numeric: true }, { key: "format", label: "Pola nomor", render: (row: Row) => str(row, "format").replaceAll("{PREFIX}", "Awalan").replaceAll("{SERIES}", "Seri").replaceAll("{PERIOD}", "Periode").replaceAll("{SEQ}", "Urutan") }];
  const fields = [
    field("docType", "Jenis dokumen", { kind: "select", options: [...docTypes, { value: "custom", label: "Jenis lainnya" }], required: true }),
    field("branchId", "Cabang", { kind: "select", options: branchOptions, required: true, value: branchOptions.length === 1 ? branchOptions[0].value : "" }),
    field("period", "Periode", { required: true, hint: "Gunakan format YYMM." }), field("prefix", "Awalan", { required: true }),
    field("padding", "Panjang urutan", { kind: "integer", min: 1, max: 10, value: 4, required: true }),
    field("format", "Format", { required: true, value: "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}",
      hint: "Sertakan {PREFIX}, {SERIES}, {PERIOD}, dan {SEQ}." }),
  ];
  const form = (row?: Row) => ({
    title: row ? "Ubah penomoran" : "Tambah penomoran", path: "/numbering", method: "PUT" as const,
    description: row ? `${docLabel(row.docType)} / ${str(row, "branchCode")} / ${str(row, "period")}`
      : "Konfigurasi berlaku untuk satu jenis dokumen, cabang, dan periode.",
    fields: row ? withValues(fields.slice(3), row) : [
      ...fields, field("customDocType", "Kode jenis lainnya", { section: "Jenis lainnya" }),
    ],
    mapValues: ({ customDocType, ...values }: Record<string, unknown>) => {
      if (!row && values.docType === "custom") {
        if (!customDocType) throw new Error("Isi kode jenis dokumen lainnya.");
        values.docType = customDocType;
      }
      return values;
    },
    extra: row ? { docType: row.docType, branchId: row.branchId, period: row.period } : undefined,
  });
  return <ResourceList screen={numbering} config={{
    endpoint: "/numbering", item: "Penomoran", columns, details: [...columns, ...pairs({ padding: "Panjang urutan" })],
    filters: [{ key: "docType", label: "Jenis dokumen", options: docTypes }, { key: "branchId", label: "Semua cabang", options: branchOptions }, { key: "period", label: "Periode" }],
    create: canEdit && branchOptions.length ? () => form() : undefined,
    actions: (row) => canEdit && branchOptions.some((branch) => branch.value === row.branchId) ? [{ label: "Ubah", edit: () => form(row) }] : [],
  }} />;
}

export function AuditScreen() {
  const user = useSession();
  const actorName = useActorName();
  // Daftar pengguna hanya terbaca oleh admin; tanpa itu filter pelaku disembunyikan.
  const people = useAll(has(user, "admin_settings:view") ? "/users" : null) ?? [];
  const branchName = (id: unknown) => user.branches.find((branch) => branch.id === id)?.name ?? "Cabang terkait";
  const columns = [
    dateColumn("at", "Waktu (WIB)", true),
    { key: "action", label: "Aksi", render: (row: Row) => auditActionLabel(str(row, "action")) },
    { key: "entity", label: "Entitas", render: (row: Row) => auditLabel(auditEntities, str(row, "entity")) },
    { key: "actorEmail", label: "Pelaku", render: (row: Row) => str(row, "actorId") || str(row, "actorEmail")
      ? actorName(row.actorId, row.actorEmail) : "Sistem" },
    { key: "reason", label: "Alasan", render: (row: Row) => str(row, "reason").replace(/^((?:Buat|Ubah|Simpan) )draft\b/, "$1draf") || "—" },
  ];
  return <ResourceList screen={audit} config={{
    endpoint: "/audit", item: "Catatan audit", paged: true, columns,
    details: [...columns,
      { key: "branchId", label: "Cabang", render: (row) => row.branchId
        ? branchName(row.branchId) : "—" },
      ...pairs({ requestId: "Referensi permintaan" }),
      { key: "entityId", label: "Data terkait", render: (row) => {
        const id = str(row, "entityId");
        if (!id) return "—";
        if (row.entity === "doc_record" && has(user, "documents:view")) return <Link
          className="button outline" href={`/documents/${encodeURIComponent(id)}`}>Buka dokumen</Link>;
        if (row.entity === "app_user" || row.entity === "auth") return actorName(id, row.entity === "auth" ? row.actorEmail : undefined);
        return "—";
      } },
      { key: "after", label: "Perubahan", render: (row) => <AuditDetails before={row.before} after={row.after}
        actorName={actorName} branchName={branchName} /> }],
    filters: [
      { key: "entity", label: "Semua entitas", options: choices(auditEntities) },
      { key: "action", label: "Semua aksi", options: choices(auditActions) },
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      ...(people.length ? [{ key: "actorId", label: "Semua pengguna", advanced: true, options: people.map((person) => ({ value: person.id, label: str(person, "name") || str(person, "email") })) }] : []),
    ],
    headerAction: has(user, "audit_log:export") ? (query) => {
      const filter = new URLSearchParams(query);
      filter.delete("offset");
      filter.delete("limit");
      return <a className="button" href={`/api/audit/export?${filter}`}><Download /> Unduh CSV</a>;
    } : undefined,
  }} />;
}
