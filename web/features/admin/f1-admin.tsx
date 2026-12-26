"use client";

import { useEffect, useState, type FormEvent } from "react";
import { Download, KeyRound, ShieldCheck, Upload } from "lucide-react";
import { api, has } from "@/lib/api";
import { settings } from "@/lib/navigation";
import { field, names, pairs, reason, withValues } from "@/lib/screen-fields";
import { PageHeader } from "@/components/page-header";
import { ResourceList, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { Select } from "@/components/select";

function findSetting(path: string) {
  return settings.find((item) => item.path === path)!;
}

type EffectiveAccess = {
  userId: string;
  name: string;
  email: string;
  active: boolean;
  roles: { id: string; code: string; name: string }[];
  permissions: string[];
  permissionMatrix: Record<string, string[]>;
  branches: { id: string; code: string; name: string }[];
  hasCostingAccess: boolean;
  isOwnerScoped: boolean;
  riskyPairs: { id: string; label: string }[];
};

export function EffectiveAccessScreen() {
  const user = useSession();
  const screen = findSetting("/pengaturan/hak-efektif");
  const canViewAll = has(user, "admin_settings:view");
  const [targetId, setTargetId] = useState("me");
  const [users, setUsers] = useState<{ id: string; name: string; email: string }[]>([]);
  const [access, setAccess] = useState<EffectiveAccess>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    if (!canViewAll) return;
    api<{ data: { id: string; name: string; email: string }[] | null }>("/users")
      .then(({ data }) => setUsers(data ?? []))
      .catch(() => {});
  }, [canViewAll]);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError("");
    api<{ data: EffectiveAccess }>(`/users/${encodeURIComponent(targetId)}/effective-access`, { signal: controller.signal })
      .then(({ data }) => {
        if (!controller.signal.aborted) {
          setAccess(data);
          setLoading(false);
        }
      })
      .catch((err: Error) => {
        if (!controller.signal.aborted) {
          setError(err.message);
          setAccess(undefined);
          setLoading(false);
        }
      });
    return () => controller.abort();
  }, [targetId]);

  const matrixRows = access
    ? Object.entries(access.permissionMatrix ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([resource, actions]) => ({
        id: resource,
        resource,
        actions: actions.join(", "),
      }))
    : [];

  return <>
    <PageHeader title={screen.title} />
    <div className="filters">
      <label className="filter-field">
        <Select aria-label="Pilih pengguna" value={targetId} onChange={(e) => setTargetId(e.target.value)}>
          <option value="me">Akun saya ({user.name})</option>
          {canViewAll && users.filter((item) => item.id !== user.id).map((item) => (
            <option key={item.id} value={item.id}>{item.name} ({item.email})</option>
          ))}
        </Select>
      </label>
    </div>
    {loading ? <EmptyState icon={ShieldCheck} title="Memuat hak efektif…" />
      : error ? <EmptyState icon={ShieldCheck} title="Gagal memuat hak efektif" description={error} />
      : access && (
        <div className="panel" style={{ maxWidth: 960 }}>
          <dl className="detail-grid">
            <div><dt>Pengguna</dt><dd><strong>{access.name}</strong> ({access.email})</dd></div>
            <div><dt>Status</dt><dd><Status tone={access.active ? "good" : "bad"}>{access.active ? "Aktif" : "Nonaktif"}</Status></dd></div>
            <div><dt>Peran</dt><dd>{names(access.roles)}</dd></div>
            <div><dt>Cabang</dt><dd>{names(access.branches)}</dd></div>
            <div><dt>Akses harga pokok / margin</dt><dd>{access.hasCostingAccess ? "Ya (costing:view)" : "Tidak (kolom biaya disembunyikan)"}</dd></div>
            <div><dt>Pembatasan milik sendiri</dt><dd>{access.isOwnerScoped ? "Ya (owner_id)" : "Tidak"}</dd></div>
            {access.riskyPairs?.length > 0 && (
              <div className="wide">
                <dt>Peringatan pemisahan tugas (SoD)</dt>
                <dd>{access.riskyPairs.map((item) => item.label).join(" · ")}</dd>
              </div>
            )}
          </dl>
          <div style={{ padding: "0 16px 16px" }}>
            <DataTable
              title="Matriks izin efektif"
              rows={matrixRows}
              columns={[
                { key: "resource", label: "Resource", render: (row) => row.resource },
                { key: "actions", label: "Aksi yang diizinkan", render: (row) => row.actions },
              ]}
            />
          </div>
        </div>
      )}
  </>;
}

export function UserDefaultsScreen() {
  const user = useSession();
  const screen = findSetting("/pengaturan/default-saya");
  const [warehouses, setWarehouses] = useState<{ id: string; code: string; name: string; branchId: string; type: string; active: boolean }[]>([]);
  const [defaults, setDefaults] = useState<{
    defaultBranchId: string | null;
    defaultWarehouseId: string | null;
    resolvedBranchId: string | null;
    resolvedWarehouseId: string | null;
  }>();
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [defaultBranch, setDefaultBranch] = useState("");
  const [defaultWarehouse, setDefaultWarehouse] = useState("");
  const [passwordOpen, setPasswordOpen] = useState(false);

  async function load() {
    setError("");
    try {
      const [defRes, whRes] = await Promise.all([
        api<{ data: typeof defaults }>("/user/defaults"),
        has(user, ["inventory:view", "branches:view"])
          ? api<{ data: typeof warehouses | null }>("/warehouses?active=true").then((r) => (r.data ?? []).filter((warehouse) => warehouse.active && warehouse.type === "regular"))
          : Promise.resolve([]),
      ]);
      setDefaults(defRes.data);
      setDefaultBranch(defRes.data?.defaultBranchId ?? "");
      setDefaultWarehouse(defRes.data?.defaultWarehouseId ?? "");
      setWarehouses(whRes);
    } catch (err) {
      setError((err as Error).message);
    }
  }

  useEffect(() => { void load(); }, []); // eslint-disable-line react-hooks/exhaustive-deps

  async function saveDefaults(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setNotice("");
    setError("");
    const fd = new FormData(event.currentTarget);
    try {
      const { data } = await api<{ data: typeof defaults }>("/user/defaults", {
        method: "PUT",
        body: JSON.stringify({
          defaultBranchId: String(fd.get("defaultBranchId") ?? "").trim() || null,
          defaultWarehouseId: String(fd.get("defaultWarehouseId") ?? "").trim() || null,
        }),
      });
      setDefaults(data);
      setNotice("Default pengguna tersimpan.");
    } catch (err) {
      setError((err as Error).message);
    }
  }

  return <>
    <PageHeader title={screen.title}>
      <button type="button" className="button outline" onClick={() => setPasswordOpen(true)}>
        <KeyRound /> Ganti kata sandi
      </button>
    </PageHeader>
    {notice && <p className="notice" role="status">{notice}</p>}
    {error && <p className="form-message" style={{ margin: "12px 16px" }} role="alert">{error}</p>}
    <div className="panel" style={{ maxWidth: 640 }}>
      <form onSubmit={saveDefaults} className="form-fields">
        <label className="form-field wide">
          <span>Cabang bawaan</span>
          <Select name="defaultBranchId" value={defaultBranch} onChange={(event) => { setDefaultBranch(event.target.value); setDefaultWarehouse(""); }}>
            <option value="">Ikuti default perusahaan / pilihan sesi</option>
            {user.branches.map((branch) => <option key={branch.id} value={branch.id}>{branch.code} — {branch.name}</option>)}
          </Select>
        </label>
        <label className="form-field wide">
          <span>Gudang bawaan</span>
          <Select name="defaultWarehouseId" value={defaultWarehouse} onChange={(event) => setDefaultWarehouse(event.target.value)}>
            <option value="">Ikuti default cabang</option>
            {warehouses.filter((warehouse) => warehouse.branchId === (defaultBranch || defaults?.resolvedBranchId)).map((wh) => <option key={wh.id} value={wh.id}>{wh.code} — {wh.name}</option>)}
          </Select>
        </label>
        <div className="wide muted" style={{ fontSize: 12 }}>
          Urutan resolusi: dokumen asal → pilihan sesi → default pengguna → default perusahaan/cabang.
        </div>
        <div className="wide inline-actions" style={{ justifyContent: "flex-end" }}>
          <button type="submit" className="button primary">Simpan default</button>
        </div>
      </form>
    </div>
    {passwordOpen && (
      <DocumentForm
        title="Ganti kata sandi"
        description="Setelah kata sandi diganti, sesi lain milik akun Anda akan dicabut."
        submitLabel="Ganti kata sandi"
        fields={[
          field("currentPassword", "Kata sandi saat ini", { kind: "password", required: true }),
          field("newPassword", "Kata sandi baru", { kind: "password", required: true }),
        ]}
        onClose={() => setPasswordOpen(false)}
        onSave={async (values) => {
          await api("/auth/change-password", { method: "POST", body: JSON.stringify(values) });
          setPasswordOpen(false);
          setNotice("Kata sandi berhasil diperbarui.");
        }}
      />
    )}
  </>;
}

export function AppSettingsScreen() {
  const user = useSession();
  const screen = findSetting("/pengaturan/sistem-aplikasi");
  const canEdit = has(user, "admin_settings:create");
  const columns = pairs({
    timezone: "Zona waktu",
    dateFormat: "Format tanggal",
    numberFormat: "Format angka",
    sessionTtlMinutes: "Masa sesi (menit)",
  });
  const settingFields = [
    field("timezone", "Zona waktu", { kind: "select", required: true, options: ["Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura"].map((value) => ({ value, label: value })), hint: "Tanggal operasional pada layar memakai WIB." }),
    field("dateFormat", "Format tanggal", { kind: "select", required: true, options: ["DD-MM-YYYY", "DD/MM/YYYY", "YYYY-MM-DD", "DD MMM YYYY"].map((value) => ({ value, label: value })), hint: "Tersimpan sebagai preferensi. Sebagian layar memakai format tanggal Indonesia bawaan." }),
    field("numberFormat", "Format angka", { kind: "select", required: true, options: [{ value: "id-ID", label: "Indonesia" }, { value: "en-US", label: "Amerika Serikat" }], hint: "Tersimpan sebagai preferensi. Isian angka memakai format Indonesia." }),
    field("sessionTtlMinutes", "Masa sesi (menit)", { kind: "integer", min: 15 }),
    field("passwordMinLength", "Panjang minimal sandi", { kind: "integer", min: 8 }),
    field("passwordRequireUpper", "Wajib huruf kapital", { kind: "check" }),
    field("passwordRequireDigit", "Wajib angka", { kind: "check" }),
    field("uploadMaxBytes", "Batas ukuran unggahan (byte)", { kind: "integer", min: 1024 }),
    reason(true),
  ];

  return <ResourceList screen={screen} config={{
    endpoint: "/settings",
    item: "Pengaturan sistem",
    single: true,
    columns,
    details: [
      ...columns,
      ...pairs({
        passwordMinLength: "Panjang minimal sandi",
        passwordRequireUpper: "Wajib huruf kapital",
        passwordRequireDigit: "Wajib angka",
        uploadMaxBytes: "Batas ukuran unggahan (byte)",
        uploadAllowedMimeTypes: "Tipe file diizinkan",
      }),
    ],
    actions: (row) => canEdit ? [{
      label: "Ubah pengaturan",
      edit: () => ({
        title: "Ubah pengaturan sistem",
        path: "/settings",
        method: "PUT",
        fields: withValues(settingFields, row),
      }),
    }] : [],
  }} />;
}

const importKinds = [
  { value: "accounts", label: "Bagan akun (COA)" },
  { value: "items", label: "Barang & jasa" },
  { value: "parties", label: "Kontak" },
  { value: "stock_opening", label: "Saldo awal stok (draft)" },
  { value: "finance_opening", label: "Saldo awal keuangan (draft)" },
];

// Mirrors imports.ImportBatch: previewData is the parsed CSV rows, errors lists the failures per line.
type ImportPreview = {
  id: string;
  kind: string;
  status: string;
  totalRows: number;
  validRows: number;
  errorRows: number;
  previewData: Record<string, string>[] | null;
  errors?: { row: number; field?: string; message: string }[] | null;
};

const importStatus: Record<string, string> = { preview: "Pratinjau", committed: "Sudah disimpan", failed: "Gagal" };

export function ImportsScreen() {
  const screen = findSetting("/pengaturan/impor");
  const user = useSession();
  const canImport = has(user, "admin_settings:create");
  const permissions: Record<string, string> = { accounts: "admin_settings:create", items: "items:create", parties: "contacts:create",
    stock_opening: "inventory:create", finance_opening: "accounting:post" };
  const availableKinds = canImport ? importKinds.filter((entry) => has(user, permissions[entry.value])) : [];
  const [selection, setKind] = useState("items");
  const kind = availableKinds.some((entry) => entry.value === selection) ? selection : availableKinds[0]?.value ?? "";
  const [preview, setPreview] = useState<ImportPreview>();
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [version, setVersion] = useState(0);

  async function handlePreview(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const input = event.currentTarget.querySelector<HTMLInputElement>('input[type="file"]');
    const file = input?.files?.[0];
    if (!file) { setError("Pilih file CSV terlebih dahulu."); return; }
    setBusy(true);
    setError("");
    setNotice("");
    setPreview(undefined);
    try {
      const formData = new FormData();
      formData.append("kind", kind);
      formData.append("file", file);
      const response = await fetch("/api/imports/preview", { method: "POST", body: formData });
      const payload = await response.json().catch(() => null);
      if (!response.ok) throw new Error(payload?.error?.message ?? "Pratinjau impor gagal.");
      setPreview(payload?.data ?? payload);
      setVersion((value) => value + 1);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function handleCommit() {
    if (!preview) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await api(`/imports/${encodeURIComponent(preview.id)}/commit`, { method: "POST", body: JSON.stringify({}) });
      setNotice("Impor selesai. Semua baris valid telah disimpan.");
      setPreview(undefined);
      setVersion((value) => value + 1);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {kind && <a className="button outline" href={`/api/imports/templates/${encodeURIComponent(kind)}`} download>
        <Download /> Unduh templat CSV
      </a>}
    </PageHeader>
    {notice && <p className="notice" role="status">{notice}</p>}
    {error && <p className="form-message" style={{ margin: "12px 16px" }} role="alert">{error}</p>}
    {kind && <div className="panel" style={{ maxWidth: 880 }}>
      <form onSubmit={handlePreview} className="form-fields">
        <label className="form-field">
          <span>Jenis data</span>
          <Select value={kind} onChange={(e) => { setKind(e.target.value); setPreview(undefined); }}>
            {availableKinds.map((opt) => <option key={opt.value} value={opt.value}>{opt.label}</option>)}
          </Select>
        </label>
        <label className="form-field">
          <span>File CSV</span>
          <input type="file" accept=".csv,text/csv" />
        </label>
        {kind === "stock_opening" && <p className="muted wide">Gunakan angka tanpa titik ribuan, misalnya 1000 atau 12.5. Untuk barang terlacak, isi kolom batch atau seri pada templat.</p>}
        <div className="wide inline-actions" style={{ justifyContent: "flex-end" }}>
          <button type="submit" className="button primary" disabled={busy}>
            <Upload /> {busy ? "Memvalidasi…" : "Pratinjau & validasi"}
          </button>
        </div>
      </form>
      {preview && (
        <div style={{ padding: "0 16px 16px", borderTop: "1px solid var(--border)" }}>
          <div className="inline-actions" style={{ justifyContent: "space-between", padding: "12px 0" }}>
            <span>
              <strong>{preview.validRows}</strong> valid · <strong>{preview.errorRows}</strong> galat · {preview.totalRows} baris
            </span>
            <button type="button" className="button primary" disabled={busy || preview.errorRows > 0 || preview.validRows === 0}
              onClick={handleCommit}>
              Simpan hasil impor
            </button>
          </div>
          {!!preview.errors?.length && (
            <DataTable
              title="Baris yang galat"
              rows={preview.errors.map((item, index) => ({ id: String(index), ...item }))}
              columns={[
                { key: "row", label: "Baris", numeric: true, render: (r) => r.row },
                { key: "field", label: "Kolom", render: (r) => r.field || "—" },
                { key: "message", label: "Keterangan", render: (r) => r.message },
              ]}
            />
          )}
          {!!preview.previewData?.length && (
            <DataTable
              title="Pratinjau isi berkas"
              rows={preview.previewData.map((item, index) => ({ ...item, id: String(index) }))}
              columns={Object.keys(preview.previewData[0]).map((key) => ({ key, label: key, render: (r) => (r as Record<string, string>)[key] || "—" }))}
            />
          )}
        </div>
      )}
    </div>}
    <ResourceList key={version} screen={{ ...screen, title: "Riwayat impor", description: "Riwayat unggahan dan commit impor." }} config={{
      endpoint: "/imports",
      item: "Batch impor",
      columns: [
        { key: "kind", label: "Jenis", render: (r: Row) => importKinds.find((i) => i.value === r.kind)?.label ?? "—" },
        ...pairs({ fileName: "Nama file" }),
        { key: "status", label: "Status", render: (r: Row) => importStatus[String(r.status)] ?? "—" },
        { key: "validRows", label: "Valid", numeric: true, render: (r: Row) => String(r.validRows ?? 0) },
        { key: "errorRows", label: "Galat", numeric: true, render: (r: Row) => String(r.errorRows ?? 0) },
      ],
      filters: [{ key: "kind", label: "Semua jenis", options: importKinds.map((i) => ({ value: i.value, label: i.label })) }],
    }} />
  </>;
}
