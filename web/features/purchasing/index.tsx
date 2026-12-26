"use client";

import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { ResourceList, type ListConfig, type Pair, str } from "@/components/resource-list";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { statusColumn } from "@/lib/screen-fields";

type Rec = Record<string, unknown> & { id: string };

const money = (key: string, label: string): Pair => ({ key, label, numeric: true, render: (r) => formatDecimal(str(r, key) || "0") });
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
  };
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <ResourceList screen={screen} config={config} />;
}

const docTypeOptions = ["purchase_request", "purchase_order", "goods_receipt", "vendor_bill", "vendor_bill_match", "purchase_return", "debit_note", "payment", "cash_transfer", "cash_transaction", "transfer_request", "party_bank_account"].map((v) => ({ value: v, label: v }));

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
      { key: "docType", label: "Jenis dokumen" },
      { key: "minAmount", label: "Ambang minimum", numeric: true, render: (r) => formatDecimal(str(r, "minAmount") || "0") },
      { key: "roleName", label: "Peran penyetuju" },
      { key: "branchId", label: "Cabang", render: (r) => str(r, "branchId") || "Semua" },
      { key: "active", label: "Aktif", render: (r) => r.active ? "Ya" : "Tidak" },
    ],
    create: () => ({
      title: "Aturan persetujuan baru", path: "/approval-rules", method: "POST", label: "Simpan",
      fields: [
        { name: "docType", label: "Jenis dokumen", kind: "select", required: true, options: docTypeOptions },
        { name: "minAmount", label: "Ambang minimum", kind: "decimal", required: true },
        { name: "roleId", label: "Peran penyetuju", kind: "select", required: true, options: roles },
        { name: "branchId", label: "Cabang (kosong = semua)", kind: "select", options: branches },
        { name: "active", label: "Aktif", kind: "check", value: true },
      ],
      mapValues: (v) => ({ ...v, branchId: v.branchId || "", active: v.active !== false }),
    }),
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
  useEffect(() => {
    api<{ data: Record<string, unknown>[] }>("/approvals?status=menunggu")
      .then((r) => { setRows(r.data); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat persetujuan."); });
  }, [revision]);
  async function decide(id: string, decision: string) {
    setProblem(""); setNotice("");
    try {
      await api(`/approvals/${encodeURIComponent(id)}/decide`, { method: "POST", body: JSON.stringify({ decision, reason: reason || decision }) });
      setNotice("Keputusan tersimpan."); setReason(""); setRevision((v) => v + 1);
    } catch (e) { setProblem(e instanceof ApiError ? e.message : "Gagal menyimpan keputusan."); }
  }
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <>
    <PageHeader title={screen.title} />
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}
    <label className="form-field" style={{ maxWidth: 420 }}><span>Catatan keputusan</span>
      <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Opsional" /></label>
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Tidak ada persetujuan menunggu" description="Semua permintaan persetujuan sudah diputuskan." />
        : <DataTable rows={rows.map((r): Rec => ({ ...r, id: String(r.id) }))} title="Menunggu persetujuan" columns={[
          { key: "docType", label: "Jenis dokumen", render: (r) => String(r.docType ?? "—") }, { key: "docNumber", label: "Nomor", render: (r) => String(r.docNumber ?? r.docId ?? "—") },
          { key: "amount", label: "Nilai", numeric: true, render: (r) => formatDecimal(String(r.amount ?? "0")) },
          { key: "requiredRole", label: "Peran penyetuju", render: (r) => String(r.requiredRole ?? r.requiredRoleId ?? "—") },
          { key: "status", label: "Status", render: () => <Status tone="warn">Menunggu</Status> },
          { key: "id", label: "Aksi", render: (r) => r.canDecide
            ? <span className="inline-actions"><button className="button primary" onClick={() => void decide(String(r.id), "setujui")}>Setujui</button>
              <button className="button" onClick={() => void decide(String(r.id), "tolak")}>Tolak</button></span> : <span className="muted">Bukan penyetuju</span> },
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
  return <section style={{ marginBottom: 24 }}>
    <h2>{title}</h2>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!data ? <p className="muted" role="status">Memuat…</p> : data.length === 0 ? <p className="muted">Tidak ada data.</p>
      : <DataTable rows={data.map((r, i): Rec => ({ ...r, id: String(r.id ?? r.vendorId ?? r.docId ?? i) }))} title={title}
        columns={columns.map((c) => ({ key: c.key, label: c.label, numeric: c.numeric, render: (r: Rec) => c.render ? c.render(r) : r[c.key] == null || r[c.key] === "" ? "—" : String(r[c.key]) }))} />}
  </section>;
}

export function APAgingScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <>
    <PageHeader title={screen.title} />
    <ReportTable title="Aging utang usaha per pemasok" endpoint="/reports/ap-aging" columns={[
      { key: "vendorName", label: "Pemasok" }, money("current", "Belum jatuh tempo"), money("days1To30", "1–30 hari"),
      money("days31To60", "31–60 hari"), money("days61To90", "61–90 hari"), money("over90", "> 90 hari"), money("total", "Total"),
    ]} />
  </>;
}

export function PurchasingReportScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <>
    <PageHeader title={screen.title} />
    <ReportTable title="Pembelian per pemasok (bulan berjalan)" endpoint="/reports/purchasing" columns={[
      { key: "vendorName", label: "Pemasok" }, { key: "billCount", label: "Jumlah tagihan", numeric: true },
      money("billTotal", "Total tagihan"), money("taxTotal", "Pajak"), money("returnTotal", "Retur"), money("paidTotal", "Dibayar"),
    ]} />
    <ReportTable title="Diterima belum ditagih (GRNI)" endpoint="/reports/received-not-billed" columns={[
      { key: "docNumber", label: "Penerimaan" }, { key: "docDate", label: "Tanggal" }, { key: "vendorName", label: "Pemasok" },
      { key: "itemName", label: "Barang" }, { key: "qty", label: "Qty belum ditagih", numeric: true, render: (r) => formatDecimal(String(r.qty ?? "0")) },
      money("value", "Nilai"),
    ]} />
    <ReportTable title="Dipesan belum diterima" endpoint="/reports/ordered-not-received" columns={[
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
