"use client";

import { currentMonthStart, showDate, today } from "@/lib/business-date";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { docPerms, routeToSlug } from "./model";
import { useSession } from "@/components/session";
import { approvalDocumentHref } from "@/features/workflow/labels";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { ResourceList, type Edit, type ListConfig, type Pair, type Row, str } from "@/components/resource-list";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal, isZeroDecimal, sumDecimals, formatQty } from "@/lib/decimal";
import { statusColumn } from "@/lib/screen-fields";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";
import { ActionMenu } from "@/components/action-menu";
import { PurchaseOrderImportScreen } from "@/features/admin/access-import";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };

const money = (key: string, label: string): Pair => ({ key, label, numeric: true, render: (r) => str(r, key) ? formatDecimal(sumDecimals([str(r, key)])) : "—" });
const docStatus = statusColumn("status", "Status", {
  draft: "Draf", pending_approval: "Menunggu persetujuan", approved: "Disetujui", posted: "Diposting", cancelled: "Dibatalkan",
}, ["posted", "approved"], ["cancelled"], ["pending_approval"]);
const payStatus = statusColumn("paymentStatus", "Pembayaran", { belum: "Belum", sebagian: "Sebagian", lunas: "Lunas" }, ["lunas"], [], ["sebagian"]);
const matchStatus = statusColumn("matchStatus", "Cocok 3 arah", { cocok: "Cocok", selisih: "Selisih", tidak_berlaku: "Tidak berlaku" }, ["cocok"], ["selisih"]);

const base = (route: string) => `/${["cash-transfers", "cash-transactions"].includes(route) ? "finance" : "purchasing"}/${route}`;

const itemNames: Record<string, string> = {
  requests: "permintaan", orders: "pesanan", receipts: "penerimaan", bills: "tagihan", payments: "pembayaran",
  returns: "retur", "debit-notes": "nota koreksi", "transfer-requests": "permintaan transfer", "cash-transfers": "transfer kas",
};

function listConfig(route: string, endpoint: string, columns: Pair[], extra: Partial<ListConfig> = {}): ListConfig {
  return {
    endpoint, item: itemNames[route] ?? route, columns, paged: true,
    createHref: `${base(route)}/new`, detailHref: (row) => `${base(route)}/${encodeURIComponent(row.id)}`, ...extra,
  };
}

export function PurchaseListScreen({ path }: { path: string }) {
  const user = useSession();
  const importing = useSearchParams().get("import") === "1";
  const kind = purchasingListKinds[path];
  const screen = findScreen(path);
  const [vendors, setVendors] = useState<{ value: string; label: string }[]>([]);
  useEffect(() => {
    if (kind !== "orders") return;
    apiAll<{ id: string; name: string; isSupplier?: boolean }>("/parties")
      .then((r) => setVendors((r.data ?? []).filter((p) => p.isSupplier !== false).map((v) => ({ value: v.id, label: v.name }))))
      .catch(() => undefined);
  }, [kind]);
  const configs: Record<string, ListConfig> = {
    "requests": listConfig("requests", "/purchase-requests", [
      { key: "number", label: "Nomor", render: (row) => str(row, "number") || "Draf" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, { key: "status", label: "Status", render: docStatus.render },
      statusColumn("orderStatus", "Dipesan", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
    ], { filters: [{ key: "status", label: "Status", options: [{ value: "draft", label: "Draf" }, { value: "posted", label: "Diposting" }, { value: "pending_approval", label: "Menunggu persetujuan" }] }] }),
    "orders": listConfig("orders", "/purchase-orders", [
      { key: "number", label: "Nomor", render: (row) => str(row, "number") || (row.status === "cancelled" ? "—" : "Draf") }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) },
      { key: "neededDate", label: "Dibutuhkan", render: (r: Row) => str(r, "neededDate") ? showDate(str(r, "neededDate")) : "—" }, { ...docStatus, render: (r: Row) => r.onHold === true ? <Status tone="warn">Ditahan</Status> : docStatus.render?.(r) },
      statusColumn("receiveStatus", "Diterima", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh", ditutup: "Ditutup" }, ["penuh"], [], ["sebagian"]),
      statusColumn("billStatus", "Ditagih", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
      { key: "grandTotal", label: "Total", numeric: true, render: (r: Row) =>
        (str(r, "currency") && r.currency !== "IDR" ? String(r.currency) + " " : "") + formatDecimal(str(r, "grandTotal") || "0") },
    ], {
      importKind: "purchase_orders",
      importHref: "/purchasing/orders?import=1",
      filters: [
        { key: "q", label: "Cari nomor / pemasok", server: true },
        { key: "status", label: "Status", server: true, options: [
          { value: "draft", label: "Draf" }, { value: "pending_approval", label: "Menunggu persetujuan" },
          { value: "approved", label: "Disetujui" }, { value: "posted", label: "Diposting" }, { value: "cancelled", label: "Dibatalkan" },
        ] },
        { key: "vendorId", label: "Pemasok", server: true, advanced: true, options: vendors },
      ],
    }),
    "receipts": listConfig("receipts", "/goods-receipts", [
      { key: "number", label: "Nomor", render: (row) => str(row, "number") || (row.status === "cancelled" ? "—" : "Draf") }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, docStatus,
      statusColumn("billStatus", "Ditagih", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
    ]),
    "bills": listConfig("bills", "/vendor-bills", [
      { key: "vendorBillNo", label: "Nomor tagihan" }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, docStatus, matchStatus,
      money("amountPayable", "Total tagihan"), money("outstandingAmount", "Sisa utang"), payStatus,
    ], { filters: [{ key: "status", label: "Status", options: [{ value: "draft", label: "Draf" }, { value: "posted", label: "Diposting" }, { value: "pending_approval", label: "Menunggu persetujuan" }] }] }),
    "payments": listConfig("payments", "/payments", [
      { key: "number", label: "Nomor", render: (row) => str(row, "number") || (row.status === "cancelled" ? "—" : "Draf") }, { key: "vendorName", label: "Pemasok" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, docStatus,
      { key: "kind", label: "Jenis", render: (r) => r.kind === "advance" ? "Uang muka" : "Pembayaran" },
      money("amount", "Jumlah"), money("bankAmount", "Kas/bank keluar"),
    ]),
    "returns": listConfig("returns", "/purchase-returns", [
      { key: "number", label: "Nomor" }, { key: "vendorName", label: "Pemasok" }, { key: "receiptNumber", label: "Penerimaan" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, docStatus,
    ]),
    "debit-notes": listConfig("debit-notes", "/debit-notes", [
      { key: "number", label: "Nomor" }, { key: "vendorName", label: "Pemasok" }, { key: "billNumber", label: "Tagihan" },
      { key: "direction", label: "Arah", render: (r) => r.direction === "credit" ? "Kredit" : "Debit" }, docStatus, money("grandTotal", "Total"),
    ]),
    "transfer-requests": listConfig("transfer-requests", "/transfer-requests", [
      { key: "number", label: "Nomor", render: (row) => str(row, "number") || (row.status === "approved" ? "Menunggu posting" : row.status === "cancelled" ? "—" : "Draf") }, { key: "fromWarehouseName", label: "Gudang asal" }, { key: "toWarehouseName", label: "Gudang tujuan" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, docStatus,
      statusColumn("dispatchStatus", "Dikirim", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh" }, ["penuh"], [], ["sebagian"]),
    ]),
    "cash-transfers": listConfig("cash-transfers", "/cash-transfers", [
      { key: "number", label: "Nomor" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, docStatus, money("amount", "Jumlah"), money("fee", "Biaya"),
    ], { createLabel: "Buat transfer" }),
    "cash-transactions": listConfig("cash-transactions", "/cash-transactions", [
      { key: "number", label: "Nomor" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, docStatus,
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
  if (kind === "orders" && importing) return <PurchaseOrderImportScreen />;
  const slug = routeToSlug[kind];
  const canCreate = slug ? has(user, docPerms[slug].create) : has(user, "purchase_orders:create");
  const createOptions = kind === "orders" && has(user, "purchase_orders:view")
    ? [{ href: "/purchasing/requests?status=posted", label: "Buat dari permintaan pembelian" }]
    : ["receipts", "bills"].includes(kind) && has(user, "purchase_orders:view")
      ? [{ href: "/purchasing/orders?status=posted", label: "Buat dari pesanan pembelian" }] : undefined;
  return <ResourceList screen={screen} config={canCreate ? { ...config, createOptions }
    : { ...config, create: undefined, createHref: undefined }} />;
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
      { key: "code", label: "Kode" }, { key: "name", label: "Nama" }, { key: "ratePercent", label: "Tarif", numeric: true, render: (row) => {
        const value = str(row, "ratePercent");
        return value ? formatDecimal(value.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "")) + "%" : "—";
      } },
      { key: "accountId", label: "Akun utang pajak", render: (r) => accounts.find((a) => a.value === r.accountId)?.label ?? "—" },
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
  quotation: "Penawaran", sales_order: "Pesanan penjualan", sales_invoice: "Faktur penjualan",
  customer_receipt: "Penerimaan pelanggan", stock_disposal: "Pemusnahan stok", stock_count: "Stok opname",
  ar_ap_offset: "Kompensasi piutang dan utang", party_bank_account: "Rekening bank pemasok",
};
// Jenis yang diterima API aturan persetujuan; sisanya hanya dipakai untuk label.
const docTypeOptions = [
  "purchase_request", "purchase_order", "goods_receipt", "vendor_bill", "vendor_bill_match", "purchase_return",
  "debit_note", "payment", "cash_transfer", "cash_transaction", "transfer_request", "party_bank_account",
  "quotation", "sales_order", "sales_invoice", "customer_receipt", "stock_disposal", "ar_ap_offset",
].map((v) => ({ value: v, label: docTypeNames[v] ?? v }));
const approvalDocLabel = (value: string) => docTypeNames[value.trim().toLowerCase()] ?? "Jenis dokumen tidak dikenal";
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
    api<{ data: { id: string; name: string }[] }>("/roles").then((r) => {
      setRoles((r.data ?? []).map((role) => ({ value: role.id, label: role.name })));
    }).catch(() => undefined);
  }, []);
  // Aturan berjenjang (APR-03): /approval-rules/multi-level menyimpan level, pemicu, dan ambang; POST dengan id = ubah.
  const form = (row?: Row): Edit => ({
    title: row ? "Ubah aturan persetujuan" : "Aturan persetujuan baru", path: "/approval-rules/multi-level", method: "POST", label: "Simpan",
    fields: [
      { name: "docType", label: "Jenis dokumen", kind: "select", required: true, options: docTypeOptions, value: row ? str(row, "docType") : "" },
      { name: "level", label: "Level berjenjang", kind: "integer", min: 1, value: row ? str(row, "level") : "1", required: true },
      { name: "triggerKind", label: "Pemicu", kind: "select", required: true, options: triggerKindOptions, value: (row && str(row, "triggerKind")) || "amount" },
      { name: "minAmount", label: "Nominal minimum dokumen", kind: "decimal", required: true, value: row ? str(row, "minAmount") : "" },
      { name: "thresholdValue", label: "Ambang pemicu (mis. persen diskon atau selisih)", kind: "decimal", value: row ? str(row, "thresholdValue") : "" },
      { name: "roleId", label: "Peran penyetuju", kind: "select", required: true, options: roles, value: row ? str(row, "roleId") : "" },
      { name: "branchId", label: "Cabang (kosong = semua)", kind: "select", options: branches, value: row ? str(row, "branchId") : "" },
      { name: "active", label: "Aktif", kind: "check", value: row ? row.active !== false : true },
    ],
    mapValues: (v) => ({ ...v, ...(row && { id: row.id }) }),
  });
  const config: ListConfig = {
    endpoint: "/approval-rules/multi-level", item: "aturan persetujuan",
    titleOf: (r) => approvalDocLabel(str(r, "docType")),
    columns: [
      { key: "docType", label: "Jenis dokumen", render: (r) => approvalDocLabel(str(r, "docType")) },
      { key: "level", label: "Level", numeric: true },
      { key: "triggerKind", label: "Pemicu", render: (r) => triggerKindOptions.find((t) => t.value === r.triggerKind)?.label ?? "—" },
      { key: "minAmount", label: "Nominal minimum", numeric: true, render: (r) => formatDecimal(str(r, "minAmount") || "0") },
      { key: "thresholdValue", label: "Ambang pemicu", numeric: true, render: (r) => str(r, "thresholdValue") ? formatDecimal(str(r, "thresholdValue")) : "—" },
      { key: "roleName", label: "Peran penyetuju" },
      { key: "branchId", label: "Cabang", render: (r) => r.branchId ? branches.find((b) => b.value === r.branchId)?.label ?? "—" : "Semua" },
      { key: "active", label: "Aktif", render: (r) => r.active ? "Ya" : "Tidak" },
    ],
    create: () => form(),
    actions: (row) => [{ label: "Ubah", edit: () => form(row) }],
  };
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <ResourceList screen={screen} config={config} />;
}

export function ApprovalsScreen({ path }: { path: string }) {
  const user = useSession();
  const screen = findScreen(path);
  const [rows, setRows] = useState<Record<string, unknown>[]>();
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [problem, setProblem] = useState("");
  const [revision, setRevision] = useState(0);
  const [reason, setReason] = useState("");
  const [statusFilter, setStatusFilter] = useState("menunggu");
  const [docTypeFilter, setDocTypeFilter] = useState("");
  useEffect(() => {
    const qs = new URLSearchParams({ status: statusFilter });
    if (docTypeFilter) qs.set("docType", docTypeFilter);
    apiAll<Record<string, unknown> & { id?: string }>(`/approvals?${qs}`)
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
    <Toast message={notice} onShown={clearNotice} />
    <div className="report-filters inline-filters">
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
        <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Wajib jika ditolak" /></label>
    </div>
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Tidak ada persetujuan" description="Tidak ada permintaan persetujuan pada filter ini." />
        : <DataTable rows={rows.map((r): Rec => ({ ...r, id: String(r.id) }))} title="Daftar persetujuan" detailHref={approvalDocumentHref} detailLinkLabel="Buka dokumen" detailTitle={(row) => str(row, "docNumber") || approvalDocLabel(str(row, "docType"))} columns={[
          { key: "docType", label: "Jenis dokumen", render: (r) => docTypeNames[String(r.docType)] ?? String(r.docType ?? "—") }, { key: "docNumber", label: "Nomor", render: (r) => {
            const href = approvalDocumentHref(r);
            const label = str(r, "docNumber") || (r.docStatus === "cancelled" ? "—" : "Draf");
            return href ? <Link href={href}>{label}</Link> : label;
          } },
          { key: "branchCode", label: "Cabang", render: (r) => user.branches.find((branch) => branch.id === r.branchId)?.name || str(r, "branchCode") || "—" },
          { key: "partyName", label: "Pihak terkait", render: (r) => str(r, "partyName") || "—" },
          { key: "requesterName", label: "Pengaju", render: (r) => str(r, "requesterName") || "—" },
          { key: "docDate", label: "Tanggal dokumen", nowrap: true, render: (r) => showDate(str(r, "docDate")) },
          { key: "docStatus", label: "Status dokumen", detailOnly: true, render: (r) => docStatus.render?.({ ...r, status: r.docStatus === "submitted" ? "pending_approval" : r.docStatus }) ?? "—" },
          { key: "notes", label: "Catatan dokumen", detailOnly: true, render: (r) => str(r, "notes") || "—" },
          { key: "amount", label: "Nilai", numeric: true, render: (r) => str(r, "amount") && !(r.docType === "stock_disposal" && isZeroDecimal(str(r, "amount"))) ? formatDecimal(str(r, "amount")) : "—" },
          { key: "requiredRole", label: "Peran penyetuju", render: (r) => String(r.requiredRole || "—") },
          { key: "status", label: "Status", render: (r) => {
            const info = approvalStatusLabel[String(r.status ?? "menunggu")] ?? { label: String(r.status ?? "—") };
            return <Status tone={info.tone}>{info.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => r.status === "menunggu" && r.canDecide
            ? <ActionMenu label="Keputusan">
              <button className="button" onClick={() => void decide(String(r.id), "setujui")}>Setujui</button>
              <button className="button" onClick={() => void decide(String(r.id), "kembalikan")}>Kembalikan</button>
              <button className="button" onClick={() => void decide(String(r.id), "tolak")}>Tolak</button>
            </ActionMenu> : <span className="muted">{r.status === "menunggu" ? "Bukan penyetuju" : String(r.reason || "—")}</span> },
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
  const params = useSearchParams();
  const [asOf, setAsOf] = useState(() => params.get("asOf") || today());
  const [branchId, setBranchId] = useState(params.get("branchId") ?? "");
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
    <div className="report-filters">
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
  const params = useSearchParams();
  const [from, setFrom] = useState(() => params.get("from") || currentMonthStart());
  const [to, setTo] = useState(() => params.get("to") || today());
  const [branchId, setBranchId] = useState(params.get("branchId") ?? "");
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
    <div className="report-filters inline-filters">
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
      { key: "docNumber", label: "Penerimaan" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, { key: "vendorName", label: "Pemasok" },
      { key: "itemName", label: "Barang" }, { key: "qty", label: "Jumlah belum ditagih", numeric: true, render: (r) => formatQty(String(r.qty ?? "0")) },
      money("value", "Nilai"),
    ]} />
    <ReportTable title="Dipesan belum diterima" endpoint={`/reports/ordered-not-received${bQs.size ? `?${bQs}` : ""}`} columns={[
      { key: "docNumber", label: "Pesanan" }, { key: "docDate", label: "Tanggal", render: (r: Row) => showDate(str(r, "docDate")) }, { key: "vendorName", label: "Pemasok" },
      { key: "itemName", label: "Barang" }, { key: "qty", label: "Jumlah belum diterima", numeric: true, render: (r) => formatQty(String(r.qty ?? "0")) },
      money("value", "Nilai"),
    ]} />
  </>;
}

export const purchasingListKinds: Record<string, string> = {
  "/purchasing/requests": "requests",
  "/purchasing/orders": "orders",
  "/purchasing/receipts": "receipts",
  "/purchasing/bills": "bills",
  "/purchasing/payments": "payments",
  "/purchasing/returns": "returns",
  "/purchasing/debit-notes": "debit-notes",
  "/purchasing/transfer-requests": "transfer-requests",
  "/purchasing/terms-templates": "terms-templates",
  "/finance/cash-transfers": "cash-transfers",
  "/finance/cash-transactions": "cash-transactions",
};

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export { has } from "@/lib/api";
