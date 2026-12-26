"use client";

import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { ResourceList, type ListConfig, type Pair, str } from "@/components/resource-list";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal, sumDecimals } from "@/lib/decimal";
import { statusColumn } from "@/lib/screen-fields";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";

type Rec = Record<string, unknown> & { id: string };

const money = (key: string, label: string): Pair => ({ key, label, numeric: true, render: (r) => formatDecimal(sumDecimals([str(r, key) || "0"])) });
const docStatus = statusColumn("status", "Status", {
  draft: "Draft", pending_approval: "Menunggu persetujuan", approved: "Disetujui", posted: "Diposting", cancelled: "Dibatalkan",
}, ["posted"], ["cancelled"], ["pending_approval", "approved"]);
const payStatus = statusColumn("paymentStatus", "Pembayaran", { belum: "Belum", sebagian: "Sebagian", lunas: "Lunas" }, ["lunas"], [], ["sebagian"]);
const matchStatus = statusColumn("matchStatus", "Cocok 3 arah", { cocok: "Cocok", selisih: "Selisih", tidak_berlaku: "Tidak berlaku" }, ["cocok"], ["selisih"]);

const base = (route: string) => `/pembelian/${route}`;

function listConfig(route: string, endpoint: string, columns: Pair[], extra: Partial<ListConfig> = {}): ListConfig {
  return {
    endpoint, item: route, columns, paged: true,
    createHref: `${base(route)}/baru`, detailHref: (row) => `${base(route)}/${encodeURIComponent(row.id)}`, ...extra,
  };
}

export function PurchaseListScreen({ path }: { path: string }) {
  const kind = purchasingListKinds[path];
  const screen = findScreen(path);
  const configs: Record<string, ListConfig> = {
    "permintaan": listConfig("permintaan", "/purchase-requests", [
      { key: "number", label: "Nomor" }, { key: "docDate", label: "Tanggal" }, { key: "status", label: "Status", render: docStatus.render },
      statusColumn("orderStatus", "Dipesan", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
    ], { filters: [{ key: "status", label: "Status", options: [{ value: "draft", label: "Draft" }, { value: "posted", label: "Diposting" }, { value: "pending_approval", label: "Menunggu persetujuan" }] }] }),
    "pesanan": listConfig("pesanan", "/purchase-orders", [
      { key: "number", label: "Nomor" }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal" }, docStatus,
      statusColumn("receiveStatus", "Diterima", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh", ditutup: "Ditutup" }, ["penuh"], [], ["sebagian"]),
      statusColumn("billStatus", "Ditagih", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
      money("grandTotal", "Total"),
    ], { filters: [{ key: "status", label: "Status", options: [{ value: "draft", label: "Draft" }, { value: "posted", label: "Diposting" }, { value: "pending_approval", label: "Menunggu persetujuan" }] }] }),
    "penerimaan": listConfig("penerimaan", "/goods-receipts", [
      { key: "number", label: "Nomor" }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal" }, docStatus,
      statusColumn("billStatus", "Ditagih", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
    ]),
    "tagihan": listConfig("tagihan", "/vendor-bills", [
      { key: "vendorBillNo", label: "Nomor tagihan" }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal" }, docStatus, matchStatus,
      money("amountPayable", "Jumlah dibayar"), money("outstandingAmount", "Sisa utang"), payStatus,
    ], { filters: [{ key: "status", label: "Status", options: [{ value: "draft", label: "Draft" }, { value: "posted", label: "Diposting" }, { value: "pending_approval", label: "Menunggu persetujuan" }] }] }),
    "pembayaran": listConfig("pembayaran", "/payments", [
      { key: "number", label: "Nomor" }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal" }, docStatus,
      { key: "kind", label: "Jenis", render: (r) => r.kind === "advance" ? "Uang muka" : "Pembayaran" },
      money("amount", "Jumlah"), money("bankAmount", "Kas/bank keluar"),
    ]),
    "retur": listConfig("retur", "/purchase-returns", [
      { key: "number", label: "Nomor" }, { key: "vendorName", label: "Pemasok" }, { key: "receiptNumber", label: "Penerimaan" }, { key: "docDate", label: "Tanggal" }, docStatus,
    ]),
    "nota-koreksi": listConfig("nota-koreksi", "/debit-notes", [
      { key: "number", label: "Nomor" }, { key: "vendorName", label: "Pemasok" }, { key: "billNumber", label: "Tagihan" },
      { key: "direction", label: "Arah", render: (r) => r.direction === "credit" ? "Kredit" : "Debit" }, docStatus, money("grandTotal", "Total"),
    ]),
    "permintaan-transfer": listConfig("permintaan-transfer", "/transfer-requests", [
      { key: "number", label: "Nomor" }, { key: "fromWarehouseName", label: "Gudang asal" }, { key: "toWarehouseName", label: "Gudang tujuan" }, { key: "docDate", label: "Tanggal" }, docStatus,
      statusColumn("dispatchStatus", "Dikirim", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
    ]),
    "transfer-kas": listConfig("transfer-kas", "/cash-transfers", [
      { key: "number", label: "Nomor" }, { key: "docDate", label: "Tanggal" }, docStatus, money("amount", "Jumlah"), money("fee", "Biaya"),
    ], { createLabel: "Buat transfer" }),
    "transaksi-kas": listConfig("transaksi-kas", "/cash-transactions", [
      { key: "number", label: "Nomor" }, { key: "docDate", label: "Tanggal" }, docStatus,
      { key: "direction", label: "Arah", render: (r) => r.direction === "masuk" ? "Masuk" : "Keluar" }, money("amount", "Jumlah"),
    ], { createLabel: "Buat transaksi" }),
    "terms-templates": {
      endpoint: "/terms-templates", item: "template syarat", columns: [{ key: "code", label: "Kode" }, { key: "name", label: "Nama" }, { key: "content", label: "Isi" }, { key: "active", label: "Aktif", render: (r) => r.active ? "Ya" : "Tidak" }],
      create: () => ({
        title: "Template syarat baru", path: "/terms-templates", method: "POST", label: "Simpan",
        fields: [
          { name: "code", label: "Kode", required: true }, { name: "name", label: "Nama", required: true },
          { name: "content", label: "Isi syarat & ketentuan", kind: "textarea", required: true },
          { name: "active", label: "Aktif", kind: "check", value: true },
        ],
        mapValues: (v) => ({ ...v, active: v.active !== false }),
      }),
      actions: (row) => [{
        label: "Ubah",
        edit: () => ({
          title: "Ubah template syarat", path: `/terms-templates/${encodeURIComponent(row.id)}`, method: "PUT", label: "Simpan",
          fields: [
            { name: "code", label: "Kode", required: true, value: str(row, "code") },
            { name: "name", label: "Nama", required: true, value: str(row, "name") },
            { name: "content", label: "Isi syarat & ketentuan", kind: "textarea", required: true, value: str(row, "content") },
            { name: "active", label: "Aktif", kind: "check", value: row.active !== false },
          ],
          mapValues: (v) => ({ ...v, active: v.active !== false }),
        }),
      }],
    },
  };
  const config = configs[kind];
  if (!screen || !config) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <ResourceList screen={screen} config={config} />;
}

export function WithholdingTypesScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [accounts, setAccounts] = useState<{ value: string; label: string }[]>([]);
  useEffect(() => {
    api<{ data: { id: string; code: string; name: string }[] }>("/accounts").then((r) => {
      setAccounts((r.data ?? []).map((a) => ({ value: a.id, label: `${a.code} - ${a.name}` })));
    }).catch(() => undefined);
  }, []);
  const config: ListConfig = {
    endpoint: "/withholding-types", item: "jenis potongan pajak",
    columns: [
      { key: "code", label: "Kode" }, { key: "name", label: "Nama" }, { key: "ratePercent", label: "Tarif %" },
      { key: "accountId", label: "Akun utang pajak", render: (r) => accounts.find((a) => a.value === r.accountId)?.label ?? str(r, "accountId") },
      { key: "effectiveFrom", label: "Berlaku mulai" },
      { key: "verified", label: "Terverifikasi", render: (r) => r.verified ? "Ya" : "Belum diverifikasi" },
      { key: "active", label: "Aktif", render: (r) => r.active ? "Ya" : "Tidak" },
    ],
    create: () => ({
      title: "Jenis potongan PPh baru", path: "/withholding-types", method: "POST", label: "Simpan",
      fields: [
        { name: "code", label: "Kode", required: true }, { name: "name", label: "Nama", required: true },
        { name: "ratePercent", label: "Tarif %", kind: "decimal", required: true },
        { name: "accountId", label: "Akun utang pajak", kind: "select", options: accounts, required: true },
        { name: "effectiveFrom", label: "Berlaku mulai", kind: "date", required: true },
        { name: "effectiveTo", label: "Berlaku sampai (opsional)", kind: "date" },
        { name: "verified", label: "Tarif sudah diverifikasi", kind: "check" },
        { name: "active", label: "Aktif", kind: "check", value: true },
      ],
      mapValues: (v) => ({ ...v, active: v.active !== false }),
    }),
  };
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <ResourceList screen={screen} config={config} />;
}

export function BankAccountsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [accounts, setAccounts] = useState<{ value: string; label: string }[]>([]);
  const [branches, setBranches] = useState<{ value: string; label: string }[]>([]);
  useEffect(() => {
    api<{ data: { id: string; code: string; name: string }[] }>("/accounts").then((r) => {
      setAccounts((r.data ?? []).map((a) => ({ value: a.id, label: `${a.code} - ${a.name}` })));
    }).catch(() => undefined);
  }, []);
  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => {
      setBranches((r.data ?? []).map((b) => ({ value: b.id, label: b.name })));
    }).catch(() => undefined);
  }, []);
  const config: ListConfig = {
    endpoint: "/bank-accounts", item: "rekening kas/bank",
    columns: [
      { key: "code", label: "Kode" }, { key: "name", label: "Nama" }, { key: "branchName", label: "Cabang" },
      { key: "accountName", label: "Akun GL" }, { key: "bankName", label: "Bank" }, { key: "accountNumber", label: "Nomor rekening" },
      { key: "active", label: "Aktif", render: (r) => r.active ? "Ya" : "Tidak" },
    ],
    create: () => ({
      title: "Rekening kas/bank baru", path: "/bank-accounts", method: "POST", label: "Simpan",
      fields: [
        { name: "branchId", label: "Cabang", kind: "select", options: branches, required: true },
        { name: "code", label: "Kode", required: true }, { name: "name", label: "Nama", required: true },
        { name: "accountId", label: "Akun GL", kind: "select", options: accounts, required: true },
        { name: "bankName", label: "Nama bank" }, { name: "accountNumber", label: "Nomor rekening" },
        { name: "active", label: "Aktif", kind: "check", value: true },
      ],
      mapValues: (v) => ({ ...v, active: v.active !== false }),
    }),
    actions: (row) => [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah rekening kas/bank", path: `/bank-accounts/${encodeURIComponent(row.id)}`, method: "PUT", label: "Simpan",
        fields: [
          { name: "name", label: "Nama", required: true, value: str(row, "name") },
          { name: "bankName", label: "Nama bank", value: str(row, "bankName") },
          { name: "accountNumber", label: "Nomor rekening", value: str(row, "accountNumber") },
          { name: "active", label: "Aktif", kind: "check", value: row.active !== false },
        ],
        mapValues: (v) => ({ ...v, active: v.active !== false }),
      }),
    }],
  };
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <ResourceList screen={screen} config={config} />;
}

const docTypeNames: Record<string, string> = {
  purchase_request: "Permintaan pembelian", purchase_order: "Pesanan pembelian", goods_receipt: "Penerimaan barang",
  vendor_bill: "Tagihan pemasok", vendor_bill_match: "Selisih tagihan", purchase_return: "Retur pembelian",
  debit_note: "Nota koreksi", payment: "Pembayaran", payment_batch: "Batch pembayaran", expense_claim: "Klaim beban/kas kecil",
  cash_transfer: "Transfer kas", cash_transaction: "Transaksi kas", transfer_request: "Permintaan transfer",
  sales_order: "Pesanan penjualan", stock_disposal: "Pemusnahan stok", stock_count: "Stok opname",
  ar_ap_offset: "Kompensasi/selisih kecil", party_bank_account: "Rekening bank pemasok",
};
const docTypeOptions = Object.keys(docTypeNames).map((v) => ({ value: v, label: docTypeNames[v] ?? v }));
const triggerKindOptions = [
  { value: "amount", label: "Nominal dokumen" },
  { value: "discount_percent", label: "Persen diskon" },
  { value: "credit_limit", label: "Limit kredit" },
  { value: "match_variance", label: "Selisih 3-way match" },
  { value: "stock_count_variance", label: "Selisih stok opname" },
  { value: "manual", label: "Manual" },
];

export function ApprovalRulesScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [roles, setRoles] = useState<{ value: string; label: string }[]>([]);
  const [branches, setBranches] = useState<{ value: string; label: string }[]>([]);
  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => {
      setBranches((r.data ?? []).map((b) => ({ value: b.id, label: b.name })));
    }).catch(() => undefined);
  }, []);
  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/roles").then((r) => {
      const list = (r.data ?? []).map((role) => ({ value: role.id, label: role.name }));
      setRoles(list.length ? list : ["role-pemilik", "role-manajer_penjualan", "role-finance", "role-akuntan"].map((v) => ({ value: v, label: v })));
    }).catch(() => setRoles(["role-pemilik", "role-manajer_penjualan", "role-finance", "role-akuntan"].map((v) => ({ value: v, label: v }))));
  }, []);
  const config: ListConfig = {
    endpoint: "/approval-rules", item: "aturan persetujuan",
    columns: [
      { key: "docType", label: "Jenis dokumen", render: (r) => docTypeNames[str(r, "docType")] ?? str(r, "docType") },
      { key: "level", label: "Level", numeric: true, render: (r) => String(r.level ?? 1) },
      { key: "triggerKind", label: "Pemicu", render: (r) => triggerKindOptions.find((t) => t.value === r.triggerKind)?.label ?? (str(r, "triggerKind") || "Nominal dokumen") },
      { key: "minAmount", label: "Ambang minimum", numeric: true, render: (r) => formatDecimal(str(r, "thresholdValue") || str(r, "minAmount") || "0") },
      { key: "roleName", label: "Peran penyetuju" },
      { key: "branchId", label: "Cabang", render: (r) => str(r, "branchId") || "Semua" },
      { key: "active", label: "Aktif", render: (r) => r.active ? "Ya" : "Tidak" },
    ],
    create: () => ({
      title: "Aturan persetujuan baru", path: "/approval-rules", method: "POST", label: "Simpan",
      fields: [
        { name: "docType", label: "Jenis dokumen", kind: "select", required: true, options: docTypeOptions },
        { name: "level", label: "Level berjenjang (1, 2, ...)", value: "1", required: true },
        { name: "triggerKind", label: "Pemicu kondisi", kind: "select", options: triggerKindOptions, value: "amount" },
        { name: "minAmount", label: "Ambang minimum", kind: "decimal", required: true },
        { name: "thresholdValue", label: "Nilai ambang khusus (opsional)", kind: "decimal" },
        { name: "roleId", label: "Peran penyetuju", kind: "select", required: true, options: roles },
        { name: "branchId", label: "Cabang (kosong = semua)", kind: "select", options: branches },
        { name: "active", label: "Aktif", kind: "check", value: true },
      ],
      mapValues: (v) => ({
        ...v,
        level: Math.max(1, parseInt(String(v.level ?? "1"), 10) || 1),
        triggerKind: v.triggerKind || "amount",
        thresholdValue: v.thresholdValue || undefined,
        branchId: v.branchId || "",
        active: v.active !== false,
      }),
    }),
    actions: (row) => [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah aturan persetujuan", path: `/approval-rules/${encodeURIComponent(row.id)}`, method: "PUT", label: "Simpan",
        fields: [
          { name: "docType", label: "Jenis dokumen", kind: "select", required: true, options: docTypeOptions, value: str(row, "docType") },
          { name: "level", label: "Level berjenjang (1, 2, ...)", value: String(row.level ?? 1), required: true },
          { name: "triggerKind", label: "Pemicu kondisi", kind: "select", options: triggerKindOptions, value: str(row, "triggerKind") || "amount" },
          { name: "minAmount", label: "Ambang minimum", kind: "decimal", required: true, value: str(row, "minAmount") },
          { name: "thresholdValue", label: "Nilai ambang khusus (opsional)", kind: "decimal", value: str(row, "thresholdValue") },
          { name: "roleId", label: "Peran penyetuju", kind: "select", required: true, options: roles, value: str(row, "roleId") },
          { name: "branchId", label: "Cabang (kosong = semua)", kind: "select", options: branches, value: str(row, "branchId") },
          { name: "active", label: "Aktif", kind: "check", value: row.active !== false },
        ],
        mapValues: (v) => ({
          ...v,
          level: Math.max(1, parseInt(String(v.level ?? "1"), 10) || 1),
          triggerKind: v.triggerKind || "amount",
          thresholdValue: v.thresholdValue || undefined,
          branchId: v.branchId || "",
          active: v.active !== false,
        }),
      }),
    }],
  };
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <ResourceList screen={screen} config={config} />;
}

export function ApprovalsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [rows, setRows] = useState<Record<string, unknown>[]>();
  const [notice, setNotice] = useState("");
  const [problem, setProblem] = useState("");
  const [revision, setRevision] = useState(0);
  const [reason, setReason] = useState("");
  const [statusFilter, setStatusFilter] = useState("menunggu");
  const [docTypeFilter, setDocTypeFilter] = useState("");
  useEffect(() => {
    const qs = new URLSearchParams({ status: statusFilter });
    if (docTypeFilter) qs.set("docType", docTypeFilter);
    api<{ data: Record<string, unknown>[] }>(`/approvals?${qs}`)
      .then((r) => { setRows(r.data); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat persetujuan."); });
  }, [revision, statusFilter, docTypeFilter]);
  async function decide(id: string, decision: "setujui" | "tolak" | "kembalikan") {
    if ((decision === "tolak" || decision === "kembalikan") && !reason.trim()) {
      setProblem("Alasan wajib diisi untuk menolak atau mengembalikan permintaan.");
      return;
    }
    setProblem(""); setNotice("");
    try {
      await api(`/approvals/${encodeURIComponent(id)}/decide`, { method: "POST", body: JSON.stringify({ decision, reason: reason.trim() || decision }) });
      setNotice("Keputusan tersimpan."); setReason(""); setRevision((v) => v + 1);
    } catch (e) { setProblem(e instanceof ApiError ? e.message : "Gagal menyimpan keputusan."); }
  }
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const approvalStatusLabel: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
    menunggu: { label: "Menunggu", tone: "warn" },
    disetujui: { label: "Disetujui", tone: "good" },
    ditolak: { label: "Ditolak", tone: "bad" },
    dikembalikan: { label: "Dikembalikan", tone: "warn" },
  };
  return <>
    <PageHeader title={screen.title} />
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}
    <div className="form-fields" style={{ maxWidth: 820, marginBottom: 12 }}>
      <label className="form-field"><span>Status</span>
        <Select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
          <option value="menunggu">Menunggu</option>
          <option value="semua">Semua</option>
        </Select></label>
      <label className="form-field"><span>Jenis dokumen</span>
        <Select value={docTypeFilter} onChange={(e) => setDocTypeFilter(e.target.value)}>
          <option value="">Semua jenis</option>
          {docTypeOptions.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
        </Select></label>
      <label className="form-field"><span>Alasan / catatan keputusan</span>
        <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Wajib untuk tolak / kembalikan" /></label>
    </div>
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Tidak ada persetujuan" description="Tidak ada permintaan persetujuan pada filter ini." />
        : <DataTable rows={rows.map((r): Rec => ({ ...r, id: String(r.id) }))} title="Daftar persetujuan" columns={[
          { key: "docType", label: "Jenis dokumen", render: (r) => docTypeNames[String(r.docType)] ?? String(r.docType ?? "—") }, { key: "docNumber", label: "Nomor", render: (r) => String(r.docNumber ?? "Belum bernomor") },
          { key: "level", label: "Level", render: (r) => r.maxLevel ? `${String(r.currentLevel ?? 1)} / ${String(r.maxLevel)}` : "1" },
          { key: "amount", label: "Nilai", numeric: true, render: (r) => formatDecimal(String(r.amount ?? "0")) },
          { key: "requiredRole", label: "Peran penyetuju", render: (r) => String(r.requiredRole ?? r.requiredRoleId ?? "—") },
          { key: "status", label: "Status", render: (r) => {
            const info = approvalStatusLabel[String(r.status ?? "menunggu")] ?? { label: String(r.status ?? "—") };
            return <Status tone={info.tone}>{info.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => r.status === "menunggu" && r.canDecide
            ? <span className="inline-actions">
              <button className="button primary" onClick={() => void decide(String(r.id), "setujui")}>Setujui</button>
              <button className="button" onClick={() => void decide(String(r.id), "kembalikan")}>Kembalikan</button>
              <button className="button" onClick={() => void decide(String(r.id), "tolak")}>Tolak</button>
            </span> : <span className="muted">{r.status === "menunggu" ? "Bukan penyetuju" : String(r.decisionReason ?? "—")}</span> },
        ]} />}
  </>;
}

function ReportTable({ title, endpoint, columns }: { title: string; endpoint: string; columns: Pair[] }) {
  const [data, setData] = useState<Record<string, unknown>[]>();
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api<{ data: Record<string, unknown>[] }>(endpoint)
      .then((r) => { setData(r.data); setProblem(""); })
      .catch((e: unknown) => { setData([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat laporan."); });
  }, [endpoint]);
  return <section className="report-section">
    <h2>{title}</h2>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!data ? <p className="muted" role="status">Memuat…</p> : data.length === 0 ? <p className="muted">Tidak ada data.</p>
      : <DataTable rows={data.map((r, i): Rec => ({ ...r, id: String(i) }))} title={title}
        columns={columns.map((c) => ({ key: c.key, label: c.label, numeric: c.numeric, sum: c.numeric && c.key !== "qty" && c.key !== "billCount", render: (r: Rec) => c.render ? c.render(r) : r[c.key] == null || r[c.key] === "" ? "—" : String(r[c.key]) }))} />}
  </section>;
}

export function APAgingScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [asOf, setAsOf] = useState(() => new Date().toISOString().slice(0, 10));
  const [branchId, setBranchId] = useState("");
  const [branches, setBranches] = useState<{ id: string; name: string }[]>([]);
  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
  }, []);
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const qs = new URLSearchParams();
  if (asOf) qs.set("asOf", asOf);
  if (branchId) qs.set("branchId", branchId);
  const endpoint = `/reports/ap-aging${qs.size ? `?${qs}` : ""}`;
  return <>
    <PageHeader title={screen.title} />
    <div className="form-fields" style={{ maxWidth: 520, marginBottom: 16 }}>
      <label className="form-field"><span>Per tanggal</span><DateInput value={asOf} onChange={(e) => setAsOf(e.target.value)} /></label>
      <label className="form-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
          <option value="">Semua cabang</option>
          {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
    </div>
    <ReportTable title="Aging utang usaha per pemasok" endpoint={endpoint} columns={[
      { key: "vendorName", label: "Pemasok" }, money("current", "Belum jatuh tempo"), money("days1To30", "1–30 hari"),
      money("days31To60", "31–60 hari"), money("days61To90", "61–90 hari"), money("over90", "> 90 hari"), money("total", "Total"),
    ]} />
  </>;
}

export function PurchasingReportScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [from, setFrom] = useState(() => new Date().toISOString().slice(0, 8) + "01");
  const [to, setTo] = useState(() => new Date().toISOString().slice(0, 10));
  const [branchId, setBranchId] = useState("");
  const [branches, setBranches] = useState<{ id: string; name: string }[]>([]);
  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
  }, []);
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const pQs = new URLSearchParams();
  if (from) pQs.set("from", from);
  if (to) pQs.set("to", to);
  if (branchId) pQs.set("branchId", branchId);
  const bQs = new URLSearchParams();
  if (branchId) bQs.set("branchId", branchId);
  return <>
    <PageHeader title={screen.title} />
    <div className="form-fields" style={{ maxWidth: 680, marginBottom: 16 }}>
      <label className="form-field"><span>Dari tanggal</span><DateInput value={from} onChange={(e) => setFrom(e.target.value)} /></label>
      <label className="form-field"><span>Sampai tanggal</span><DateInput value={to} onChange={(e) => setTo(e.target.value)} /></label>
      <label className="form-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
          <option value="">Semua cabang</option>
          {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
    </div>
    <ReportTable title="Pembelian per pemasok" endpoint={`/reports/purchasing${pQs.size ? `?${pQs}` : ""}`} columns={[
      { key: "vendorName", label: "Pemasok" }, { key: "billCount", label: "Jumlah tagihan", numeric: true },
      money("billTotal", "Total tagihan"), money("taxTotal", "Pajak"), money("returnTotal", "Retur"), money("paidTotal", "Dibayar"),
    ]} />
    <ReportTable title="Diterima belum ditagih (GRNI)" endpoint={`/reports/received-not-billed${bQs.size ? `?${bQs}` : ""}`} columns={[
      { key: "docNumber", label: "Penerimaan" }, { key: "docDate", label: "Tanggal" }, { key: "vendorName", label: "Pemasok" },
      { key: "itemName", label: "Barang" }, { key: "qty", label: "Qty belum ditagih", numeric: true, render: (r) => formatDecimal(String(r.qty ?? "0")) },
      money("value", "Nilai"),
    ]} />
    <ReportTable title="Dipesan belum diterima" endpoint={`/reports/ordered-not-received${bQs.size ? `?${bQs}` : ""}`} columns={[
      { key: "docNumber", label: "Pesanan" }, { key: "docDate", label: "Tanggal" }, { key: "vendorName", label: "Pemasok" },
      { key: "itemName", label: "Barang" }, { key: "qty", label: "Qty belum diterima", numeric: true, render: (r) => formatDecimal(String(r.qty ?? "0")) },
      money("value", "Nilai"),
    ]} />
  </>;
}

export const purchasingListKinds: Record<string, string> = {
  "/pembelian/permintaan": "permintaan",
  "/pembelian/pesanan": "pesanan",
  "/pembelian/penerimaan": "penerimaan",
  "/pembelian/tagihan": "tagihan",
  "/pembelian/pembayaran": "pembayaran",
  "/pembelian/retur": "retur",
  "/pembelian/nota-koreksi": "nota-koreksi",
  "/pembelian/permintaan-transfer": "permintaan-transfer",
  "/pembelian/template-syarat": "terms-templates",
  "/keuangan/transfer-kas": "transfer-kas",
  "/keuangan/transaksi-kas": "transaksi-kas",
};

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export { has } from "@/lib/api";
