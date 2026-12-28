"use client";

import { permissionResources, permissionActions, readableCode } from "@/lib/display-labels";
import { useEffect, useRef, useState, type FormEvent } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { FileFormatInput, TransferColumns } from "@/components/transfer-options";
import { canImportKind, downloadFile, type FileFormat, type TransferColumn } from "@/lib/data-transfer";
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
  const screen = findSetting("/settings/effective-permissions");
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
        resource: permissionResources[resource] ?? readableCode(resource),
        actions: actions.map((action) => permissionActions[action] ?? readableCode(action)).join(", "),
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
            <div><dt>Akses harga pokok / margin</dt><dd>{access.hasCostingAccess ? "Ya" : "Tidak (kolom biaya disembunyikan)"}</dd></div>
            <div><dt>Pembatasan milik sendiri</dt><dd>{access.isOwnerScoped ? "Ya" : "Tidak"}</dd></div>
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
                { key: "resource", label: "Modul", render: (row) => row.resource },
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
  const screen = findSetting("/settings/my-defaults");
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
  const screen = findSetting("/settings/application");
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
    field("sessionTtlMinutes", "Masa sesi (menit)", { kind: "integer", min: 15, max: 10080 }),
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

type ImportMode = "create" | "update";
type ImportKind = {
  kind: string;
  label: string;
  naturalKey?: string;
  modes: ImportMode[];
  columns: TransferColumn[];
};

type ImportPreview = {
  id: string;
  status: string;
  mode: ImportMode;
  fileFormat: FileFormat;
  columns: string[];
  totalRows: number;
  validRows: number;
  errorRows: number;
  previewData: Record<string, string>[] | null;
  errors?: { row: number; field?: string; message: string }[] | null;
  committedSummary?: { created: number; updated: number };
  committedIds?: string[] | null;
};

const importStatus: Record<string, string> = { preview: "Pratinjau", committed: "Sudah disimpan", failed: "Gagal" };
const modeLabel = { create: "Tambah baru", update: "Perbarui yang sudah ada" };

const purchaseOrderImport: ImportKind = {
  kind: "purchase_orders",
  label: "Pesanan Pembelian",
  modes: ["create"],
  columns: [
    { key: "vendor_code", label: "Kode pemasok", required: true },
    { key: "branch_code", label: "Kode cabang", required: true },
    { key: "doc_date", label: "Tanggal pesanan", required: true },
    { key: "item_sku", label: "SKU barang", required: true },
    { key: "qty", label: "Kuantitas", required: true },
    { key: "po_group", label: "Grup pesanan", required: false },
    { key: "needed_date", label: "Tanggal dibutuhkan", required: false },
    { key: "uom_code", label: "Kode satuan", required: false },
    { key: "unit_price", label: "Harga satuan", required: false },
    { key: "discount_percent", label: "Diskon (%)", required: false },
    { key: "warehouse_code", label: "Kode gudang", required: false },
    { key: "payment_term_code", label: "Kode termin pembayaran", required: false },
    { key: "currency", label: "Mata uang", required: false },
    { key: "notes", label: "Catatan pesanan", required: false },
    { key: "line_notes", label: "Catatan baris", required: false },
  ],
};

export function PurchaseOrderImportScreen() {
  const user = useSession();
  const [notice, setNotice] = useState("");
  if (!canImportKind(user, purchaseOrderImport.kind)) {
    return <EmptyState icon={ShieldCheck} title="Akses impor pesanan pembelian ditolak" />;
  }
  return <>
    <PageHeader title="Impor Pesanan Pembelian">
      <Link className="button" href="/purchasing/orders">Kembali ke daftar</Link>
    </PageHeader>
    {notice && <PurchaseOrderImportNotice message={notice} />}
    <ImportWizard kinds={[purchaseOrderImport]} requestedKind={purchaseOrderImport.kind} onCommit={setNotice} />
  </>;
}

function PurchaseOrderImportNotice({ message }: { message: string }) {
  return <p className="notice" role="status">{message} <Link href="/purchasing/orders?status=draft">Lihat draf pesanan pembelian</Link></p>;
}

export function ImportsScreen() {
  const screen = findSetting("/settings/import");
  const user = useSession();
  const requestedKind = useSearchParams().get("kind");
  const [kinds, setKinds] = useState<ImportKind[]>();
  const [kindError, setKindError] = useState("");
  const [version, setVersion] = useState(0);
  const [notice, setNotice] = useState<{ message: string; kind: string }>();
  useEffect(() => {
    const controller = new AbortController();
    api<{ data: ImportKind[] | null }>("/imports/kinds", { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setKinds(data ?? []); })
      .catch((err: Error) => { if (!controller.signal.aborted) setKindError(err.message); });
    return () => controller.abort();
  }, []);

  const allowed = (kinds ?? []).filter((entry) => canImportKind(user, entry.kind));
  const requested = allowed.find((entry) => entry.kind === requestedKind);
  return <>
    <PageHeader title={screen.title} />
    {notice && (notice.kind === "purchase_orders" ? <PurchaseOrderImportNotice message={notice.message} />
      : <p className="notice" role="status">{notice.message}</p>)}
    {kindError ? <p className="form-message" role="alert">{kindError}</p> : !kinds ? <p className="muted" role="status">Memuat jenis impor…</p>
      : requestedKind === "purchase_orders" && !requested ? <p className="notice">Impor pesanan pembelian tidak tersedia untuk akun ini.</p>
      : allowed.length ? <ImportWizard key={requestedKind} kinds={allowed} requestedKind={requestedKind} onCommit={(message, kind) => {
        setNotice({ message, kind });
        setVersion((value) => value + 1);
      }} /> : <p className="notice">Anda belum memiliki izin mengimpor jenis data yang tersedia.</p>}
    <ResourceList key={version} screen={{ ...screen, title: "Riwayat impor", description: "Riwayat unggahan dan penyimpanan impor." }} config={{
      endpoint: "/imports",
      item: "Impor",
      columns: [
        { key: "kind", label: "Jenis", render: (row: Row) => kinds?.find((entry) => entry.kind === row.kind)?.label ?? "—" },
        ...pairs({ fileName: "Nama berkas" }),
        { key: "status", label: "Status", render: (row: Row) => importStatus[String(row.status)] ?? "—" },
        { key: "validRows", label: "Valid", numeric: true },
        { key: "errorRows", label: "Galat", numeric: true },
      ],
      filters: [{ key: "kind", label: "Semua jenis", options: kinds?.map((entry) => ({ value: entry.kind, label: entry.label })) ?? [] }],
    }} />
  </>;
}

function ImportWizard({ kinds, requestedKind, onCommit }: {
  kinds: ImportKind[];
  requestedKind: string | null;
  onCommit: (message: string, kind: string) => void;
}) {
  const [kind, setKind] = useState(kinds.find((entry) => entry.kind === requestedKind) ?? kinds[0]);
  const [mode, setMode] = useState<ImportMode>(kind.modes[0]);
  const [preview, setPreview] = useState<ImportPreview>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState<"preview" | "commit" | "template">();
  const pending = useRef(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const [format, setFormat] = useState<FileFormat>("csv");
  const [selected, setSelected] = useState(() => kind.columns.map((column) => column.key));

  async function run(action: NonNullable<typeof busy>, request: () => Promise<void>) {
    if (pending.current) return;
    pending.current = true;
    setBusy(action);
    setError("");
    try {
      await request();
    } catch (err) {
      const message = (err as Error).message;
      setError(message.startsWith("Berkas impor yang sama sudah pernah dikomit")
        ? "Berkas ini sudah pernah diimpor." : message);
    } finally {
      setBusy(undefined);
      pending.current = false;
    }
  }

  function resetPreview() {
    setPreview(undefined);
    setError("");
  }

  function handlePreview(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const file = fileInput.current?.files?.[0];
    resetPreview();
    if (!file || !/\.(csv|xlsx)$/i.test(file.name)) { setError("Pilih berkas CSV atau Excel (.xlsx)."); return; }
    if (file.size > 10 * 1024 * 1024) { setError("Ukuran berkas maksimal 10 MB."); return; }
    void run("preview", async () => {
      const body = new FormData();
      body.set("kind", kind.kind);
      body.set("mode", mode);
      body.set("file", file);
      const { data } = await api<{ data: ImportPreview }>("/imports/preview", { method: "POST", body });
      setPreview(data);
    });
  }

  const canCommit = preview?.status === "preview" && preview.errorRows === 0 && preview.validRows > 0
    && preview.validRows === preview.totalRows && !preview.errors?.length;
  const labelFor = (key: string) => kind.columns.find((column) => column.key === key)?.label ?? "Kolom tidak dikenal";
  const previewColumns = (preview?.columns ?? Object.keys(preview?.previewData?.[0] ?? {})).filter((key) => kind.columns.some((column) => column.key === key));

  return <div className="panel">
    {error && <p className="form-message" role="alert">{error}</p>}
    <form onSubmit={handlePreview} className="form-fields">
      <label className="form-field"><span>Jenis data</span>
        <Select disabled={!!busy} value={kind.kind} onChange={(event) => {
          const next = kinds.find((entry) => entry.kind === event.target.value);
          if (!next) return;
          setKind(next);
          setMode(next.modes[0]);
          setSelected(next.columns.map((column) => column.key));
          if (fileInput.current) fileInput.current.value = "";
          resetPreview();
        }}>
          {kinds.map((entry) => <option key={entry.kind} value={entry.kind}>{entry.label}</option>)}
        </Select>
      </label>
      <label className="form-field"><span>Mode impor</span>
        <Select disabled={!!busy} value={mode} onChange={(event) => { setMode(event.target.value as ImportMode); resetPreview(); }}>
          {kind.modes.map((value) => <option key={value} value={value}>{modeLabel[value]}</option>)}
        </Select>
      </label>
      {mode === "update" && <p className="muted wide">Data dicocokkan dengan {kind.naturalKey ? labelFor(kind.naturalKey) : "kode"}. Hanya kolom dalam berkas yang diperbarui. Sel kosong mempertahankan nilai sebelumnya.</p>}
      <label className="form-field wide"><span>Berkas CSV atau Excel (.xlsx)</span>
        <input type="file" ref={fileInput} accept=".csv,.xlsx" required disabled={!!busy} onChange={resetPreview} />
      </label>
      {kind.kind === "stock_opening" && <p className="muted wide">Gunakan angka tanpa pemisah ribuan, misalnya 1000 atau 12.5. Isi kolom batch atau seri untuk barang terlacak.</p>}
      {kind.kind === "purchase_orders" && <p className="muted wide">
        Setiap baris berisi satu barang. Baris dengan pemasok, cabang, tanggal, dan kode grup (<code>po_group</code>) yang sama menjadi satu pesanan. Pesanan disimpan sebagai draf.
      </p>}
      <div className="wide inline-actions">
        <button type="submit" className="button primary" disabled={!!busy}><Upload /> {busy === "preview" ? "Memvalidasi…" : "Pratinjau & validasi"}</button>
      </div>
    </form>
    <details>
      <summary className="form-header">Templat impor</summary>
      <div className="form-fields">
        <FileFormatInput value={format} onChange={setFormat} />
        <TransferColumns key={kind.kind} columns={kind.columns} selected={selected} onChange={setSelected} />
        <div className="wide inline-actions">
          <button type="button" className="button outline" disabled={!!busy || !selected.length} onClick={() => void run("template", async () => {
            const columns = kind.columns.filter((column) => selected.includes(column.key)).map((column) => column.key).join(",");
            await downloadFile(`/imports/templates/${encodeURIComponent(kind.kind)}?${new URLSearchParams({ format, columns })}`, `${kind.kind}.${format}`);
          })}><Download /> Unduh templat</button>
        </div>
      </div>
    </details>
    {preview && <div className="import-preview">
      <div className="inline-actions">
        <span><strong>{preview.validRows}</strong> valid · <strong>{preview.errorRows}</strong> galat · {preview.totalRows} baris</span>
        <button type="button" className="button primary" disabled={!!busy || !canCommit} onClick={() => {
          if (!canCommit) return;
          void run("commit", async () => {
            const { data } = await api<{ data: ImportPreview }>(`/imports/${encodeURIComponent(preview.id)}/commit`, { method: "POST" });
            const summary = data.committedSummary;
            if (kind.kind === "purchase_orders") {
              const count = data.committedIds?.length ?? summary?.created;
              onCommit(count === undefined ? "Pesanan pembelian disimpan sebagai draf." : `${count} draf pesanan pembelian dibuat.`, kind.kind);
            } else {
              onCommit(summary ? `Impor selesai. ${summary.created} ditambahkan dan ${summary.updated} diperbarui.` : "Impor selesai.", kind.kind);
            }
            setPreview(undefined);
            if (fileInput.current) fileInput.current.value = "";
          });
        }}>{busy === "commit" ? "Menyimpan…" : kind.kind === "purchase_orders" ? "Buat draf pesanan" : "Simpan hasil impor"}</button>
      </div>
      {!!preview.errors?.length && <DataTable title="Baris yang galat"
        rows={preview.errors.map((item, index) => ({ id: String(index), ...item }))}
        columns={[
          { key: "row", label: "Baris", numeric: true, render: (row) => row.row },
          { key: "field", label: "Kolom", render: (row) => row.field ? labelFor(row.field) : "—" },
          { key: "message", label: "Keterangan", render: (row) => row.message },
        ]} />}
      {!!preview.previewData?.length && !!previewColumns.length && <DataTable<{ id: string; values: Record<string, string> }> title="Pratinjau isi berkas"
        rows={preview.previewData.map((values, index) => ({ id: String(index), values }))}
        columns={previewColumns.map((key) => ({ key, label: labelFor(key), render: (row) => row.values[key] || "—" }))} />}
    </div>}
  </div>;
}
