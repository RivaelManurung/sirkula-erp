"use client";

import { today, currentMonthStart } from "@/lib/business-date";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect, useRef, useState, useCallback } from "react";
import { CircleAlert, Printer, ShieldAlert } from "lucide-react";
import { DocumentForm } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { ResourceList, type ListConfig, type Pair, str } from "@/components/resource-list";
import { useAll } from "@/lib/use-all";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError, has } from "@/lib/api";
import { formatDecimal, formatUnitPrice, formatQty } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { reason as reasonField, statusColumn } from "@/lib/screen-fields";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";
import { loadAll } from "../catalog/options";
import { salesDocRouteMap } from "@/lib/sales";
import { salesDocPerms } from "./model";
import { priceItemsBody, statementDocumentNumber, statementRows, trimDecimal } from "./payload";
import { PriceItemsEditor, type PriceItemRow } from "./price-items";
import { BatchTraceResult } from "./trace";
import { Toast } from "@/components/toast";
import { ReservationDetail } from "./reservation-detail";
import { showDate } from "@/lib/business-date";

type Rec = Record<string, unknown> & { id: string };

const quantity = (key: string, label: string) => ({
  key,
  label,
  numeric: true,
  render: (r: Rec) => formatQty(str(r, key) || "0"),
});

const money = (key: string, label: string) => ({
  key,
  label,
  numeric: true,
  render: (r: Rec) => formatUnitPrice(str(r, key) || "0"),
});

const textCol = (key: string, label: string) => ({
  key,
  label,
  render: (r: Rec) => str(r, key) || "—",
});

const policyLabel: Record<string, string> = { warn: "Peringatan", block: "Blokir", allow: "Izinkan" };

const docStatus = statusColumn(
  "status",
  "Status",
  {
    draft: "Draf",
    pending_approval: "Menunggu persetujuan",
    approved: "Disetujui",
    posted: "Diposting",
    cancelled: "Dibatalkan",
  },
  ["posted", "approved"],
  ["cancelled"],
  ["pending_approval"],
);

const fulfillStatus = (key: string, label: string) =>
  statusColumn(
    key,
    label,
    { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh", ditutup: "Ditutup" },
    ["penuh"],
    [],
    ["sebagian"],
  );

const payStatus = statusColumn(
  "paymentStatus",
  "Pembayaran",
  { belum: "Belum", sebagian: "Sebagian", lunas: "Lunas" },
  ["lunas"],
  [],
  ["sebagian"],
);

const docNumberColumn: Pair = { key: "docNumber", label: "Nomor", render: (r) => str(r, "docNumber") || "Draf" };

const findScreen = (path: string) => screens.find((s) => s.path === path);

function salesListConfig(route: string, endpoint: string, item: string, columns: Pair[], extra: Partial<ListConfig> = {}): ListConfig {
  return {
    endpoint,
    item,
    columns,
    paged: true,
    createHref: `/sales/${route}/new`,
    detailHref: (row) => `/sales/${route}/${encodeURIComponent(row.id)}`,
    ...extra,
  };
}

export function SalesListScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [customers, setCustomers] = useState<{ value: string; label: string }[]>([]);
  useEffect(() => {
    if (path !== "/sales/orders") return;
    let live = true;
    loadAll<{ id: string; name: string }>("/parties?kind=customer&active=true").then((rows) => {
      if (live) setCustomers(rows.map((row) => ({ value: row.id, label: row.name })));
    }).catch(() => undefined);
    return () => { live = false; };
  }, [path]);
  const statusFilter = {
    key: "status",
    label: "Status",
    options: [
      { value: "draft", label: "Draf" },
      { value: "pending_approval", label: "Menunggu persetujuan" },
      { value: "approved", label: "Disetujui" },
      { value: "posted", label: "Diposting" },
      { value: "cancelled", label: "Dibatalkan" },
    ],
  };

  const configs: Record<string, ListConfig> = {
    "/sales/quotations": salesListConfig("quotations", "/quotations", "penawaran", [
      docNumberColumn,
      { key: "customerName", label: "Pelanggan" },
      { key: "docDate", label: "Tanggal" },
      { key: "validUntil", label: "Berlaku sampai" },
      docStatus,
      statusColumn("outcome", "Hasil", { terbuka: "Terbuka", menang: "Menang", kalah: "Kalah", kedaluwarsa: "Kedaluwarsa" }, ["menang"], ["kalah", "kedaluwarsa"]),
      money("grandTotal", "Total"),
    ], { filters: [{ key: "q", label: "Nomor atau pelanggan" }, statusFilter] }),

    "/sales/orders": salesListConfig("orders", "/sales-orders", "pesanan penjualan", [
      docNumberColumn,
      { key: "customerName", label: "Pelanggan" },
      { key: "docDate", label: "Tanggal" },
      docStatus,
      fulfillStatus("deliveryStatus", "Kirim"),
      fulfillStatus("invoiceStatus", "Faktur"),
      money("grandTotal", "Total"),
    ], { filters: [statusFilter, { key: "customerId", label: "Pelanggan", options: customers }] }),

    "/sales/deliveries": salesListConfig("deliveries", "/delivery-notes", "surat jalan", [
      docNumberColumn,
      { key: "customerName", label: "Pelanggan" },
      { key: "docDate", label: "Tanggal" },
      docStatus,
    ], { filters: [statusFilter] }),

    "/sales/invoices": salesListConfig("invoices", "/sales-invoices", "faktur penjualan", [
      docNumberColumn,
      { key: "customerName", label: "Pelanggan" },
      { key: "docDate", label: "Tanggal" },
      docStatus,
      money("grandTotal", "Total"),
      money("outstandingAmount", "Sisa piutang"),
      payStatus,
    ], { filters: [statusFilter] }),

    "/sales/receipts": salesListConfig("receipts", "/customer-receipts", "pembayaran pelanggan", [
      docNumberColumn,
      { key: "customerName", label: "Pelanggan" },
      { key: "docDate", label: "Tanggal" },
      { key: "kind", label: "Jenis", render: (r) => (r.kind === "advance" ? "Uang muka" : "Pembayaran") },
      docStatus,
      money("amount", "Jumlah"),
      money("bankAmount", "Kas/bank masuk"),
    ], { filters: [statusFilter] }),

    "/sales/returns": salesListConfig("returns", "/sales-returns", "retur penjualan", [
      docNumberColumn,
      { key: "customerName", label: "Pelanggan" },
      { key: "docDate", label: "Tanggal" },
      docStatus,
    ], { filters: [statusFilter] }),

    "/sales/credit-notes": salesListConfig("credit-notes", "/credit-notes", "nota kredit/debit", [
      docNumberColumn,
      { key: "customerName", label: "Pelanggan" },
      { key: "direction", label: "Arah", render: (r) => (r.direction === "debit" ? "Nota Debit" : "Nota Kredit") },
      { key: "kind", label: "Jenis", render: (r) => (r.kind === "return" ? "Retur" : "Koreksi harga") },
      docStatus,
      money("grandTotal", "Total"),
    ], { filters: [statusFilter] }),

    "/sales/offsets": salesListConfig("offsets", "/ar-ap-offsets", "kompensasi", [
      docNumberColumn,
      { key: "partyName", label: "Kontak" },
      { key: "kind", label: "Jenis", render: (r) => (r.kind === "small_diff" ? "Selisih kecil" : "Kompensasi") },
      { key: "postingDate", label: "Tanggal" },
      docStatus,
      money("amount", "Nominal"),
    ], { filters: [statusFilter] }),

    "/sales/disposals": salesListConfig("disposals", "/stock-disposals", "pemusnahan stok", [
      docNumberColumn,
      { key: "postingDate", label: "Tanggal" },
      { key: "reason", label: "Alasan" },
      docStatus,
    ], { filters: [statusFilter] }),
  };

  const config = configs[path];
  if (!screen || !config) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const route = path.split("/")[2];
  const perms = salesDocPerms[salesDocRouteMap[route]];
  const canCreate = !!perms && has(user, perms.create);
  const createOptions = route === "invoices" && has(user, "delivery_notes:view")
    ? [{ href: "/sales/deliveries?status=posted", label: "Buat dari surat jalan" }]
    : route === "orders" && has(user, "sales_orders:view")
      ? [{ href: "/sales/quotations?status=posted", label: "Buat dari penawaran" }] : undefined;
  return <ResourceList screen={screen} config={canCreate ? { ...config, createOptions } : { ...config, createHref: undefined }} />;
}

export function PriceListsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [parties, setParties] = useState<{ value: string; label: string }[]>([]);
  const [groups, setGroups] = useState<{ value: string; label: string }[]>([]);
  const user = useSession();
  const canEdit = has(user, "price_lists:create");
  const itemRows = useRef<PriceItemRow[]>([]);
  useEffect(() => {
    loadAll<{ id: string; name: string }>("/parties?kind=customer")
      .then((r) => setParties(r.map((p) => ({ value: p.id, label: p.name }))))
      .catch(() => undefined);
    api<{ data: { id: string; name: string }[] }>("/party-groups")
      .then((r) => setGroups((r.data ?? []).map((g) => ({ value: g.id, label: g.name }))))
      .catch(() => undefined);
  }, []);

  if (!screen) return null;
  const config: ListConfig = {
    endpoint: "/price-lists",
    item: "daftar harga",
    columns: [
      { key: "code", label: "Kode" },
      { key: "name", label: "Nama" },
      { key: "effectiveFrom", label: "Mulai berlaku" },
      { key: "effectiveTo", label: "Sampai" },
      { key: "priority", label: "Prioritas", numeric: true },
      { key: "active", label: "Aktif", render: (r) => (r.active ? "Ya" : "Tidak") },
    ],
    create: canEdit ? () => ({
      title: "Daftar harga baru",
      path: "/price-lists",
      method: "POST",
      label: "Simpan",
      fields: [
        { name: "code", label: "Kode", required: true },
        { name: "name", label: "Nama", required: true },
        { name: "partyId", label: "Pelanggan (opsional)", kind: "select", options: parties },
        { name: "partyGroupId", label: "Grup pelanggan (opsional)", kind: "select", options: groups },
        { name: "effectiveFrom", label: "Mulai berlaku", kind: "date", required: true },
        { name: "effectiveTo", label: "Berlaku sampai", kind: "date" },
        { name: "priority", label: "Prioritas", kind: "text", value: "0" },
        { name: "active", label: "Aktif", kind: "check", value: true },
      ],
      mapValues: (v) => ({ ...v, priority: Number(v.priority || 0), currency: "IDR", active: v.active !== false }),
    }) : undefined,
    actions: (row) => !canEdit ? [] : [
      {
        label: "Barang & harga",
        edit: async () => {
          const path = `/price-lists/${encodeURIComponent(row.id)}`;
          const [list, items, uoms] = await Promise.all([
            api<{ data: { items?: PriceItemRow[] } }>(path),
            loadAll<{ id: string; sku: string; name: string; baseUomId: string }>("/items"),
            api<{ data: { id: string; name: string }[] }>("/uoms"),
          ]);
          const initial = (list.data.items ?? []).map((line) => ({
            itemId: line.itemId, uomId: line.uomId, minQty: trimDecimal(line.minQty), unitPrice: trimDecimal(line.unitPrice),
          }));
          itemRows.current = initial;
          return {
            title: `Barang & harga — ${str(row, "name")}`,
            path: `${path}/items`,
            method: "PUT",
            label: "Simpan",
            fields: [{
              name: "items",
              label: "Barang dan harga",
              render: () => <PriceItemsEditor
                initial={initial}
                items={items.map((item) => ({ value: item.id, label: `${item.sku} — ${item.name}`, baseUomId: item.baseUomId }))}
                uoms={(uoms.data ?? []).map((uom) => ({ value: uom.id, label: uom.name }))}
                onChange={(next) => { itemRows.current = next; }}
              />,
            }],
            mapValues: () => priceItemsBody(itemRows.current),
          };
        },
      },
      {
        label: "Ubah",
        edit: () => ({
          title: `Ubah daftar harga — ${str(row, "name")}`,
          path: `/price-lists/${encodeURIComponent(row.id)}`,
          method: "PUT",
          label: "Simpan",
          fields: [
            { name: "code", label: "Kode", required: true, value: str(row, "code") },
            { name: "name", label: "Nama", required: true, value: str(row, "name") },
            { name: "partyId", label: "Pelanggan (opsional)", kind: "select", options: parties, value: str(row, "partyId") },
            { name: "partyGroupId", label: "Grup pelanggan (opsional)", kind: "select", options: groups, value: str(row, "partyGroupId") },
            { name: "effectiveFrom", label: "Mulai berlaku", kind: "date", required: true, value: str(row, "effectiveFrom") },
            { name: "effectiveTo", label: "Berlaku sampai", kind: "date", value: str(row, "effectiveTo") },
            { name: "priority", label: "Prioritas", kind: "text", value: str(row, "priority") || "0" },
            { name: "active", label: "Aktif", kind: "check", value: row.active !== false },
          ],
          mapValues: (v) => ({ ...v, priority: Number(v.priority || 0), currency: "IDR", active: v.active !== false }),
        }),
      },
    ],
  };
  return <ResourceList screen={screen} config={config} />;
}

export function TaxWithholdingSlipsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [parties, setParties] = useState<{ value: string; label: string }[]>([]);
  const [types, setTypes] = useState<{ value: string; label: string }[]>([]);
  const [invoices, setInvoices] = useState<{ value: string; label: string }[]>([]);
  useEffect(() => {
    loadAll<{ id: string; name: string }>("/parties?kind=customer")
      .then((r) => setParties(r.map((p) => ({ value: p.id, label: p.name }))))
      .catch(() => undefined);
    api<{ data: { id: string; code: string; name: string }[] }>("/withholding-types")
      .then((r) => setTypes((r.data ?? []).map((t) => ({ value: t.id, label: `${t.code} — ${t.name}` }))))
      .catch(() => undefined);
    loadAll<{ id: string; docNumber?: string; customerName?: string }>("/sales-invoices?status=posted")
      .then((r) => setInvoices(r.map((i) => ({ value: i.id, label: [i.docNumber || "Draf", i.customerName].filter(Boolean).join(" — ") }))))
      .catch(() => undefined);
  }, []);

  if (!screen) return null;
  const config: ListConfig = {
    endpoint: "/tax-withholding-slips",
    item: "bukti potong PPh masuk",
    columns: [
      { key: "slipNumber", label: "Nomor bukti potong" },
      { key: "slipDate", label: "Tanggal" },
      { key: "partyName", label: "Pelanggan" },
      money("baseAmount", "DPP"),
      money("taxAmount", "PPh"),
    ],
    create: () => ({
      title: "Catat bukti potong PPh masuk",
      path: "/tax-withholding-slips",
      method: "POST",
      label: "Simpan",
      fields: [
        { name: "branchId", label: "Cabang", kind: "select", required: true, value: user.branches[0]?.id ?? "", options: user.branches.map((b) => ({ value: b.id, label: b.name })) },
        { name: "partyId", label: "Pelanggan", kind: "select", options: parties, required: true },
        { name: "invoiceId", label: "Faktur penjualan", kind: "select", options: invoices },
        { name: "withholdingTypeId", label: "Jenis PPh", kind: "select", options: types, required: true },
        { name: "slipNumber", label: "Nomor bukti potong", required: true },
        { name: "slipDate", label: "Tanggal bukti potong", kind: "date", required: true },
        { name: "baseAmount", label: "DPP", kind: "decimal", required: true },
        { name: "taxAmount", label: "Nilai PPh", kind: "decimal", required: true },
        { name: "notes", label: "Catatan", kind: "textarea" },
      ],
    }),
  };
  return <ResourceList screen={screen} config={config} />;
}

export function StockReservationsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  if (!screen) return null;
  const config: ListConfig = {
    endpoint: "/stock-reservations",
    item: "reservasi stok",
    linkableDetail: true,
    details: [
      { key: "orderDocNumber", label: "Pesanan", render: (row) => row.salesOrderId
        ? <Link className="text-link" href={`/sales/orders/${encodeURIComponent(String(row.salesOrderId))}`}>{String(row.orderDocNumber ?? "Draf pesanan")}</Link> : "—" },
      { key: "itemName", label: "Barang", render: (row) => <Link className="text-link" href={`/inventory/items/${encodeURIComponent(String(row.itemId))}`}>{String(row.itemName)}</Link> },
      { key: "warehouseName", label: "Gudang" },
      quantity("qty", "Jumlah reservasi"),
      quantity("qtyDelivered", "Sudah dikirim"),
      quantity("remainingQty", "Sisa aktif"),
      { key: "createdAt", label: "Dibuat", render: (row) => showDate(String(row.createdAt), true) },
      { key: "updatedAt", label: "Diubah", render: (row) => showDate(String(row.updatedAt), true) },
    ],
    detailAlert: (row) => row.releaseReason ? <p className="notice">Alasan dilepas: {String(row.releaseReason)}</p> : null,
    detailContent: (row) => <ReservationDetail row={row} />,
    columns: [
      { key: "orderDocNumber", label: "Pesanan" },
      { key: "itemName", label: "Barang" },
      { key: "warehouseName", label: "Gudang" },
      quantity("qty", "Jumlah reservasi"),
      quantity("remainingQty", "Sisa aktif"),
      statusColumn("status", "Status", { aktif: "Aktif", terpenuhi: "Terpenuhi", dilepas: "Dilepas" }, ["aktif", "terpenuhi"]),
    ],
    filters: [
      {
        key: "status",
        label: "Status",
        options: [
          { value: "aktif", label: "Aktif" },
          { value: "terpenuhi", label: "Terpenuhi" },
          { value: "dilepas", label: "Dilepas" },
        ],
      },
    ],
  };
  return <ResourceList screen={screen} config={config} />;
}

export function SalesSettingsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const canEdit = has(user, ["admin_settings:create"]);
  const [data, setData] = useState<Record<string, unknown>>();
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [err, setErr] = useState("");
  const [editing, setEditing] = useState(false);

  useEffect(() => {
    api<{ data: Record<string, unknown> }>("/sales-settings")
      .then((r) => setData(r.data ?? {}))
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : "Gagal memuat pengaturan penjualan."));
  }, []);

  if (!screen) return null;
  return (
    <>
      <PageHeader title={screen.title}>
        {canEdit ? (
          <button type="button" className="button primary" onClick={() => setEditing(true)}>
            Ubah pengaturan
          </button>
        ) : null}
      </PageHeader>
      <div className="doc-body">
        {err && <div className="form-message" role="alert"><CircleAlert size={16} /><p>{err}</p></div>}
        <Toast message={notice} onShown={clearNotice} />
        {data && (
          <dl className="detail-grid" style={{ maxWidth: 640, fontSize: 13 }}>
            <dt>Wajib SO sebelum faktur</dt>
            <dd>{data.requireSoBeforeInvoice !== false ? "Ya" : "Tidak"}</dd>
            <dt>Wajib surat jalan sebelum faktur</dt>
            <dd>{data.requireDeliveryBeforeInvoice !== false ? "Ya" : "Tidak"}</dd>
            <dt>Limit kredit bawaan</dt>
            <dd className="numeric">{formatDecimal(String(data.defaultCreditLimit ?? "0.00"))}</dd>
            <dt>Blokir tunggakan lewat tempo (hari)</dt>
            <dd>{String(data.overdueDaysBlock ?? 0)}</dd>
            <dt>Kebijakan jual di bawah HPP</dt>
            <dd>{policyLabel[String(data.belowCostPolicy ?? "warn")] ?? "—"}</dd>
            <dt>Kebijakan ubah harga SO ke faktur</dt>
            <dd>{policyLabel[String(data.priceChangePolicy ?? "warn")] ?? "—"}</dd>
          </dl>
        )}
      </div>
      {editing && data && (
        <DocumentForm
          title="Ubah pengaturan penjualan"
          submitLabel="Simpan"
          fields={[
            { name: "requireSoBeforeInvoice", label: "Wajib SO sebelum faktur", kind: "check", value: data.requireSoBeforeInvoice !== false },
            { name: "requireDeliveryBeforeInvoice", label: "Wajib surat jalan sebelum faktur", kind: "check", value: data.requireDeliveryBeforeInvoice !== false },
            { name: "defaultCreditLimit", label: "Limit kredit bawaan (Rp)", kind: "decimal", value: String(data.defaultCreditLimit ?? "0.00") },
            { name: "overdueDaysBlock", label: "Blokir tunggakan (hari)", kind: "integer", value: String(data.overdueDaysBlock ?? 0) },
            {
              name: "belowCostPolicy",
              label: "Kebijakan jual di bawah HPP",
              kind: "select",
              value: String(data.belowCostPolicy ?? "warn"),
              options: [
                { value: "warn", label: "Peringatan" },
                { value: "block", label: "Blokir" },
                { value: "allow", label: "Izinkan" },
              ],
            },
            {
              name: "priceChangePolicy",
              label: "Kebijakan ubah harga SO ke faktur",
              kind: "select",
              value: String(data.priceChangePolicy ?? "warn"),
              options: [
                { value: "warn", label: "Peringatan" },
                { value: "block", label: "Blokir" },
                { value: "allow", label: "Izinkan" },
              ],
            },
          ]}
          onClose={() => setEditing(false)}
          onSave={async (values) => {
            const res = await api<{ data: Record<string, unknown> }>("/sales-settings", {
              method: "PUT",
              body: JSON.stringify({
                requireSoBeforeInvoice: values.requireSoBeforeInvoice === true,
                requireDeliveryBeforeInvoice: values.requireDeliveryBeforeInvoice === true,
                defaultCreditLimit: String(values.defaultCreditLimit ?? "0.00"),
                overdueDaysBlock: Number(values.overdueDaysBlock ?? 0),
                belowCostPolicy: String(values.belowCostPolicy ?? "warn"),
                priceChangePolicy: String(values.priceChangePolicy ?? "warn"),
              }),
            });
            setData(res.data ?? {});
            setEditing(false);
            setNotice("Pengaturan penjualan disimpan.");
          }}
        />
      )}
    </>
  );
}

export function BatchTraceScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const canPost = has(user, ["inventory:post"]);
  const [mode, setMode] = useState<"batch" | "serial">("batch");
  const [targetId, setTargetId] = useState("");
  const [batches, setBatches] = useState<{ value: string; label: string }[]>([]);
  const [serials, setSerials] = useState<{ value: string; label: string }[]>([]);
  const [result, setResult] = useState<Record<string, unknown>>();
  const [err, setErr] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [holdOpen, setHoldOpen] = useState(false);

  useEffect(() => {
    api<{ data: { id: string; batchNo?: string; itemName?: string; expiryDate?: string }[] }>("/inventory/batches")
      .then((r) => setBatches([...new Map((r.data ?? []).map((b) => [b.id, { value: b.id, label: `${b.batchNo ?? "Batch"} — ${b.itemName ?? ""}` }])).values()]))
      .catch(() => undefined);
    api<{ data: { id: string; serialNo?: string; itemName?: string }[] }>("/inventory/serials")
      .then((r) => setSerials((r.data ?? []).map((s) => ({ value: s.id, label: `${s.serialNo ?? "Seri"} — ${s.itemName ?? ""}` }))))
      .catch(() => undefined);
  }, []);

  async function lookup() {
    if (!targetId) {
      setErr("Pilih batch atau nomor seri.");
      return;
    }
    setErr("");
    setNotice("");
    try {
      const endpoint = mode === "batch" ? `/inventory/trace/batch/${encodeURIComponent(targetId)}` : `/inventory/trace/serial/${encodeURIComponent(targetId)}`;
      const res = await api<{ data: Record<string, unknown> }>(endpoint);
      setResult(res.data);
    } catch (e: unknown) {
      setErr(e instanceof ApiError ? e.message : "Gagal menelusuri batch/seri.");
    }
  }

  if (!screen) return null;
  return (
    <>
      <PageHeader title={screen.title} />
      <div className="doc-body">
        <div className="report-filters">
          <label className="form-field">
            <span>Mode</span>
            <Select value={mode} onChange={(e) => { setMode(e.target.value as "batch" | "serial"); setTargetId(""); setResult(undefined); }}>
              <option value="batch">Batch / Lot</option>
              <option value="serial">Nomor Seri</option>
            </Select>
          </label>
          <label className="form-field">
            <span>{mode === "batch" ? "Pilih Batch" : "Pilih Nomor Seri"}</span>
            <Select value={targetId} onChange={(e) => setTargetId(e.target.value)}>
              <option value="">Pilih…</option>
              {(mode === "batch" ? batches : serials).map((o) => (
                <option key={o.value} value={o.value}>{o.label}</option>
              ))}
            </Select>
          </label>
          <div className="form-field" style={{ display: "flex", gap: 8, alignItems: "flex-end" }}>
            <button type="button" className="button primary" onClick={() => void lookup()}>Telusuri</button>
            {mode === "batch" && targetId && canPost && (
              <button type="button" className="button" onClick={() => setHoldOpen(true)}>Tahan Recall Batch</button>
            )}
          </div>
        </div>
        {err && <div className="form-message" role="alert"><CircleAlert size={16} /><p>{err}</p></div>}
        <Toast message={notice} onShown={clearNotice} />
        {result && <BatchTraceResult result={result} />}
      </div>
      {holdOpen && (
        <DocumentForm
          title="Tahan recall batch"
          description="Status mutu batch akan diubah menjadi ditahan sehingga tidak dapat dikirim lagi."
          submitLabel="Tahan batch"
          fields={[reasonField(true)]}
          onClose={() => setHoldOpen(false)}
          onSave={async (values) => {
            const res = await api<{ data: Record<string, unknown> }>(`/inventory/batches/${encodeURIComponent(targetId)}/recall-hold`, {
              method: "POST",
              body: JSON.stringify({ reason: String(values.reason ?? "") }),
            });
            // Respons recall hanya memuat batch dan pelanggan terdampak.
            setResult((previous) => ({ ...previous, ...res.data }));
            setHoldOpen(false);
            setNotice("Batch berhasil ditahan untuk recall.");
          }}
        />
      )}
    </>
  );
}

export function ARAgingScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const params = useSearchParams();
  const [asOf, setAsOf] = useState(() => params.get("asOf") || today());
  const [branchId, setBranchId] = useState(params.get("branchId") ?? "");
  const [applied, setApplied] = useState({ asOf, branchId });
  const [rows, setRows] = useState<Rec[]>([]);
  const [err, setErr] = useState("");

  async function load() {
    setErr("");
    const params = new URLSearchParams();
    if (asOf) params.set("asOf", asOf);
    if (branchId) params.set("branchId", branchId);
    try {
      const res = await api<{ data: Rec[] }>(`/reports/ar-aging?${params.toString()}`);
      setApplied({ asOf, branchId });
      setRows((res.data ?? []).map((r, i) => ({ ...r, id: String(r.customerId ?? r.id ?? i) })));
    } catch (e: unknown) {
      setErr(e instanceof ApiError ? e.message : "Gagal memuat umur piutang.");
    }
  }

  useEffect(() => { void load(); // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (!screen) return null;
  return (
    <>
      <PageHeader title={screen.title} />
      <div className="doc-body">
        <div className="report-filters">
          <label className="form-field"><span>Per tanggal</span><DateInput value={asOf} onChange={(e) => setAsOf(e.target.value)} /></label>
          <label className="form-field">
            <span>Cabang</span>
            <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
              <option value="">Semua cabang</option>
              {user.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
            </Select>
          </label>
          <button type="button" className="button primary" onClick={() => void load()}>Tampilkan</button>
        </div>
        {err && <div className="form-message" role="alert"><p>{err}</p></div>}
        <DataTable
          title="Umur piutang"
          rows={rows}
          columns={[
            {
              key: "customerName",
              label: "Pelanggan",
              render: (r) => (
                <Link href={`/sales/customer-statement?${new URLSearchParams({ customerId: String(r.customerId ?? r.id), to: applied.asOf, ...(applied.branchId ? { branchId: applied.branchId } : {}) })}`}>
                  {str(r, "customerName") || str(r, "partyName")}
                </Link>
              ),
            },
            { ...money("current", "Belum jatuh tempo"), sum: true },
            { ...money("days1To30", "1–30 hari"), sum: true },
            { ...money("days31To60", "31–60 hari"), sum: true },
            { ...money("days61To90", "61–90 hari"), sum: true },
            { ...money("over90", ">90 hari"), sum: true },
            { ...money("total", "Total"), sum: true },
          ]}
        />
      </div>
    </>
  );
}

export function CustomerStatementScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const params = useSearchParams();
  const initialTo = params.get("to") || today();
  const initialCustomer = params.get("customerId") ?? "";
  const initialBranch = params.get("branchId") ?? "";
  const initialFrom = params.get("from") || `${initialTo.slice(0, 7)}-01`;
  const [customers, setCustomers] = useState<{ value: string; label: string }[]>([]);
  const [customerId, setCustomerId] = useState(initialCustomer);
  const [from, setFrom] = useState(initialFrom);
  const [to, setTo] = useState(initialTo);
  const [branchId, setBranchId] = useState(initialBranch);
  const [report, setReport] = useState<{ customerId: string; from: string; to: string; branchId: string }>();
  const [rows, setRows] = useState<Rec[]>([]);
  const [openDocuments, setOpenDocuments] = useState<Rec[]>([]);
  const [busy, setBusy] = useState(Boolean(initialCustomer));
  const [err, setErr] = useState("");

  useEffect(() => {
    loadAll<{ id: string; name: string }>("/parties?kind=customer")
      .then((r) => setCustomers(r.map((p) => ({ value: p.id, label: p.name }))))
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    setCustomerId(initialCustomer);
    setFrom(initialFrom);
    setTo(initialTo);
    setBranchId(initialBranch);
    setReport(initialCustomer ? { customerId: initialCustomer, from: initialFrom, to: initialTo, branchId: initialBranch } : undefined);
  }, [initialCustomer, initialFrom, initialTo, initialBranch]);

  useEffect(() => {
    if (!report) { setBusy(false); setRows([]); setOpenDocuments([]); return; }
    const controller = new AbortController();
    const params = new URLSearchParams({ customerId: report.customerId, from: report.from, to: report.to });
    if (report.branchId) params.set("branchId", report.branchId);
    setBusy(true);
    setRows([]);
    setOpenDocuments([]);
    setErr("");
    api<{ data: Record<string, unknown> & { openDocuments?: (Record<string, unknown> & { invoiceId: string })[] } }>(
      `/reports/customer-statement?${params}`, { signal: controller.signal },
    ).then(({ data }) => {
      if (controller.signal.aborted) return;
      setRows(statementRows(data).map((row) => row.id === "opening" ? { ...row, date: report.from } : row));
      setOpenDocuments((data.openDocuments ?? []).map((row, index) => ({
        id: String(index),
        docNumber: statementDocumentNumber(row),
        dueDate: row.dueDate,
        outstanding: row.outstanding,
      })));
      setBusy(false);
    }).catch((error: Error) => {
      if (controller.signal.aborted) return;
      setErr(error.message);
      setBusy(false);
    });
    return () => controller.abort();
  }, [report]);

  function load() {
    if (!customerId) { setErr("Pilih pelanggan terlebih dahulu."); return; }
    setReport({ customerId, from, to, branchId });
  }

  if (!screen) return null;
  const printHref = report && !busy && !err ? `/api/reports/customer-statement/print?${new URLSearchParams({
    customerId: report.customerId, from: report.from, to: report.to, ...(report.branchId ? { branchId: report.branchId } : {}),
  })}` : undefined;

  return (
    <>
      <PageHeader title={screen.title}>
        {printHref ? (
          <a className="button" href={printHref} target="_blank" rel="noreferrer">
            <Printer size={14} /> Cetak
          </a>
        ) : null}
      </PageHeader>
      <div className="doc-body">
        <div className="report-filters">
          <label className="form-field report-party">
            <span>Pelanggan</span>
            <Select value={customerId} onChange={(e) => setCustomerId(e.target.value)}>
              <option value="">Pilih pelanggan</option>
              {customers.map((c) => <option key={c.value} value={c.value}>{c.label}</option>)}
            </Select>
          </label>
          <label className="form-field"><span>Dari</span><DateInput value={from} onChange={(e) => setFrom(e.target.value)} /></label>
          <label className="form-field"><span>Sampai</span><DateInput value={to} onChange={(e) => setTo(e.target.value)} /></label>
          <label className="form-field">
            <span>Cabang</span>
            <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
              <option value="">Semua cabang</option>
              {user.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
            </Select>
          </label>
          <button type="button" className="button primary" onClick={() => void load()}>Tampilkan</button>
        </div>
        {err && <div className="form-message" role="alert"><p>{err}</p></div>}
        {busy && <p role="status" className="muted">Memuat rekening pelanggan…</p>}
        {!busy && !err && report && <><DataTable
          title="Rekening pelanggan"
          rows={rows}
          columns={[
            textCol("date", "Tanggal"),
            textCol("docNumber", "Nomor dokumen"),
            textCol("sourceTypeLabel", "Jenis dokumen"),
            money("debit", "Debit"),
            money("credit", "Kredit"),
            money("runningBalance", "Saldo"),
          ]}
        />
        <section className="report-section">
          <h2>Dokumen piutang terbuka</h2>
          {openDocuments.length ? <DataTable title="Dokumen piutang terbuka" rows={openDocuments} columns={[
            textCol("docNumber", "Nomor dokumen"),
            textCol("dueDate", "Jatuh tempo"),
            money("outstanding", "Sisa piutang"),
          ]} /> : <p className="muted">Belum ada data</p>}
        </section></>}
        {!busy && !err && !report && <p className="muted">Pilih pelanggan dan periode untuk menampilkan rekening.</p>}
      </div>
    </>
  );
}

export function SalesReportScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const params = useSearchParams();
  const user = useSession();
  const canCost = has(user, ["costing:view"]);
  const [from, setFrom] = useState(() => params.get("from") || currentMonthStart());
  const [to, setTo] = useState(() => params.get("to") || today());
  const [branchId, setBranchId] = useState(params.get("branchId") ?? "");
  const [groupBy, setGroupBy] = useState(params.get("groupBy") ?? "item");
  const [periodGroup, setPeriodGroup] = useState(groupBy);
  const services = useAll(periodGroup === "item" ? "/items?itemType=service" : null);
  const [rows, setRows] = useState<Rec[]>([]);
  const [err, setErr] = useState("");

  async function load() {
    setErr("");
    const params = new URLSearchParams({ from, to, groupBy });
    if (branchId) params.set("branchId", branchId);
    try {
      const res = await api<{ data: Rec[] }>(`/reports/sales?${params.toString()}`);
      setRows((res.data ?? []).map((r, i) => ({ ...r, id: String(r.key ?? r.id ?? i) })));
      setPeriodGroup(groupBy);
    } catch (e: unknown) {
      setErr(e instanceof ApiError ? e.message : "Gagal memuat laporan penjualan.");
    }
  }

  useEffect(() => { void load(); // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (!screen) return null;
  const nonStock = (row: Rec) => periodGroup === "item" && (!row.key || services?.some((item) => item.id === row.key));
  const adjustedRows = rows.map((row) => nonStock(row) ? { ...row, cogs: undefined, grossMargin: undefined, marginPercent: undefined } : row);
  const cols = [
    { key: "label", label: "Kelompok", render: (r: Rec) => nonStock(r) ? `${str(r, "label") || "Tanpa barang"} · Nonstok` : str(r, "label") || "—" },
    { ...money("grossSales", "Penjualan"), sum: true },
    { ...money("returns", "Retur & nota kredit"), sum: true },
    { ...money("netSales", "Penjualan bersih"), sum: true },
    ...(canCost
      ? [
          { ...money("cogs", "HPP bersih"), sum: true },
          { ...money("grossMargin", "Margin"), sum: true },
          { key: "marginPercent", label: "Margin %", numeric: true, render: (r: Rec) => r.marginPercent == null ? "—" : formatQty(str(r, "marginPercent")) },
        ]
      : []),
  ];

  return (
    <>
      <PageHeader title={screen.title} />
      <div className="doc-body">
        <div className="report-filters">
          <label className="form-field"><span>Dari</span><DateInput value={from} onChange={(e) => setFrom(e.target.value)} /></label>
          <label className="form-field"><span>Sampai</span><DateInput value={to} onChange={(e) => setTo(e.target.value)} /></label>
          <label className="form-field">
            <span>Kelompokkan per</span>
            <Select value={groupBy} onChange={(e) => setGroupBy(e.target.value)}>
              <option value="item">Barang</option>
              <option value="customer">Pelanggan</option>
              <option value="salesperson">Sales</option>
              <option value="branch">Cabang</option>
            </Select>
          </label>
          <label className="form-field">
            <span>Cabang</span>
            <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
              <option value="">Semua cabang</option>
              {user.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
            </Select>
          </label>
          <button type="button" className="button primary" onClick={() => void load()}>Tampilkan</button>
        </div>
        {err && <div className="form-message" role="alert"><p>{err}</p></div>}
        <DataTable title="Laporan penjualan" rows={adjustedRows} columns={cols} />
      </div>
    </>
  );
}

export function DeliveredNotInvoicedScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [rows, setRows] = useState<Rec[]>([]);
  const [err, setErr] = useState("");

  useEffect(() => {
    api<{ data: Rec[] }>("/reports/delivered-not-invoiced")
      .then((r) => setRows((r.data ?? []).map((x, i) => ({ ...x, id: String(i) }))))
      .catch((e: unknown) => setErr(e instanceof ApiError ? e.message : "Gagal memuat laporan."));
  }, []);

  if (!screen) return null;
  return (
    <>
      <PageHeader title={screen.title} />
      <div className="doc-body">
        {err && <div className="form-message" role="alert"><p>{err}</p></div>}
        <DataTable
          title="Dikirim belum difaktur"
          rows={rows}
          columns={[
            textCol("docNumber", "Surat jalan"),
            textCol("customerName", "Pelanggan"),
            textCol("itemName", "Barang"),
            textCol("uomName", "Satuan"),
            quantity("deliveredBaseQty", "Jumlah kirim"),
            quantity("invoicedBaseQty", "Jumlah faktur"),
            quantity("returnedBaseQty", "Jumlah retur"),
            quantity("pendingBaseQty", "Sisa belum faktur"),
          ]}
        />
      </div>
    </>
  );
}

export { Status };
