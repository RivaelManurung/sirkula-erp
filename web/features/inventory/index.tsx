"use client";

import { useSearchParams } from "next/navigation";
import { Download, Printer } from "lucide-react";
import { api, has, type Named } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { choices, field, idPath, options, pairs, q, reason, statusColumn } from "@/lib/screen-fields";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { ScreenTabs } from "@/features/admin";

function findScreen(path: string) {
  return screens.find((item) => item.path === path)!;
}

const docStatuses = {
  draft: "Draft",
  posted: "Terposting",
  cancelled: "Dibatalkan",
  dispatched: "Dikirim",
  partially_received: "Diterima sebagian",
  received: "Diterima penuh",
};

const qualityStatuses = {
  tersedia: "Tersedia",
  ditahan: "Ditahan",
  ditolak: "Ditolak",
};

export function StockBalancesScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const canExport = has(user, "inventory:export");
  const screen = findScreen("/persediaan/stok");
  return <ResourceList screen={screen} config={{
    endpoint: "/inventory/balances",
    item: "Saldo stok",
    columns: [
      ...pairs({ itemSku: "SKU", itemName: "Barang", warehouseCode: "Gudang" }),
      { key: "qty", label: "Qty", numeric: true, render: (r: Row) => formatDecimal(str(r, "qty") || "0") },
      ...(canCost ? [
        { key: "avgCost", label: "HPP rata-rata", numeric: true, render: (r: Row) => r.avgCost !== undefined ? formatDecimal(str(r, "avgCost")) : "—" },
        { key: "value", label: "Nilai stok", numeric: true, render: (r: Row) => r.value !== undefined ? formatDecimal(str(r, "value")) : "—" },
      ] : []),
    ],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "asOfDate", label: "Per tanggal (YYYY-MM-DD)" },
    ],
    headerAction: canExport ? (query) => (
      <a className="button outline" href={`/api/inventory/balances/export${query.size ? `?${query}` : ""}`} download>
        <Download /> Ekspor CSV
      </a>
    ) : undefined,
  }} />;
}

export function BatchSerialScreen() {
  const user = useSession();
  const canPost = has(user, "inventory:post");
  const screen = findScreen("/persediaan/batch-seri");
  const active = useSearchParams().get("bagian") === "seri" ? "seri" : "batch";
  const toolbar = <ScreenTabs path={screen.path} active={active} tabs={[
    { value: "batch", label: "Batch & kedaluwarsa" },
    { value: "seri", label: "Nomor seri" },
  ]} />;

  if (active === "seri") {
    return <ResourceList key="seri" screen={screen} config={{
      endpoint: "/inventory/serials",
      item: "Nomor seri",
      toolbar,
      columns: [
        ...pairs({ serialNo: "No. seri", itemSku: "SKU", itemName: "Barang", warehouseCode: "Gudang" }),
        statusColumn("status", "Status", { di_gudang: "Di gudang", dalam_perjalanan: "Dalam perjalanan", terkirim: "Terkirim", terpakai: "Terpakai", dimusnahkan: "Dimusnahkan" }),
        statusColumn("qualityStatus", "Mutu", qualityStatuses, ["tersedia"], ["ditahan"], ["ditolak"]),
      ],
      filters: [
        q("Cari nomor seri"),
        { key: "qualityStatus", label: "Semua mutu", options: choices(qualityStatuses) },
      ],
      actions: (row) => canPost ? [{
        label: "Ubah status mutu",
        edit: () => ({
          title: `Status mutu — ${str(row, "serialNo")}`,
          path: `${idPath("/inventory/serials", row)}/quality`,
          fields: [
            field("qualityStatus", "Status mutu", { kind: "select", required: true, options: choices(qualityStatuses), value: str(row, "qualityStatus") }),
            reason(true),
          ],
        }),
      }] : [],
    }} />;
  }

  return <ResourceList key="batch" screen={screen} config={{
    endpoint: "/inventory/batches",
    item: "Batch",
    toolbar,
    columns: [
      ...pairs({ batchNo: "No. batch", itemSku: "SKU", itemName: "Barang", expiryDate: "Kedaluwarsa", mfgDate: "Produksi" }),
      { key: "qty", label: "Qty", numeric: true, render: (r: Row) => formatDecimal(str(r, "qty") || "0") },
      statusColumn("qualityStatus", "Mutu", qualityStatuses, ["tersedia"], ["ditahan"], ["ditolak"]),
    ],
    filters: [
      { key: "qualityStatus", label: "Semua mutu", options: choices(qualityStatuses) },
      { key: "fefo", label: "Urutan FEFO", options: [{ value: "true", label: "FEFO (ED terdekat)" }] },
    ],
    actions: (row) => canPost ? [{
      label: "Ubah status mutu",
      edit: () => ({
        title: `Status mutu — ${str(row, "batchNo")}`,
        path: `${idPath("/inventory/batches", row)}/quality`,
        fields: [
          field("qualityStatus", "Status mutu", { kind: "select", required: true, options: choices(qualityStatuses), value: str(row, "qualityStatus") }),
          reason(true),
        ],
      }),
    }] : [],
  }} />;
}

function stockDocActions(basePath: string, row: Row, canPost: boolean, canCancel: boolean) {
  const status = str(row, "status");
  const version = row.version;
  const actions = [];
  if (status === "draft" && canPost) {
    actions.push({
      label: "Posting",
      edit: () => ({
        title: `Posting ${str(row, "number") || row.id}`,
        description: "Saldo stok dan jurnal terkait akan diperbarui dalam satu transaksi.",
        label: "Posting",
        path: `${idPath(basePath, row)}/post`,
        idempotent: true,
        versioned: true,
        extra: { version },
        fields: [],
      }),
    });
  }
  if (status === "posted" && canCancel) {
    actions.push({
      label: "Batalkan",
      edit: () => ({
        title: `Batalkan ${str(row, "number") || row.id}`,
        description: "Entri pembalik stok dan jurnal akan dicatat. Alasan wajib diisi.",
        label: "Batalkan dokumen",
        path: `${idPath(basePath, row)}/cancel`,
        idempotent: true,
        versioned: true,
        extra: { version },
        fields: [reason(true)],
      }),
    });
  }
  return actions;
}

export function StockOpeningsScreen() {
  const user = useSession();
  const canCreate = has(user, "inventory:create");
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/persediaan/saldo-awal");
  return <ResourceList screen={screen} config={{
    endpoint: "/stock-openings",
    item: "Saldo awal stok",
    detailEndpoint: (r) => idPath("/stock-openings", r),
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", notes: "Catatan" }),
      statusColumn("status", "Status", docStatuses, ["posted"], ["draft"], ["cancelled"]),
    ],
    details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", status: "Status", notes: "Catatan", lines: "Baris stok" }),
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "status", label: "Semua status", options: choices(docStatuses) },
    ],
    create: canCreate ? async () => {
      const [itemsRes, whRes, uomsRes] = await Promise.all([
        api<{ data: Named[] | null }>("/items?itemType=stock&active=true"),
        api<{ data: Named[] | null }>("/warehouses?active=true"),
        api<{ data: Named[] | null }>("/uoms?active=true"),
      ]);
      return {
        title: "Buat draft saldo awal stok",
        path: "/stock-openings",
        fields: [
          field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
          field("postingDate", "Tanggal posting", { kind: "date", required: true }),
          field("itemId", "Barang", { kind: "select", required: true, options: options(itemsRes.data ?? []) }),
          field("warehouseId", "Gudang", { kind: "select", required: true, options: options(whRes.data ?? []) }),
          field("uomId", "Satuan", { kind: "select", required: true, options: options(uomsRes.data ?? []) }),
          field("qty", "Qty", { required: true, hint: "Contoh: 10 atau 12.5" }),
          field("unitCost", "Biaya satuan", { kind: "decimal", required: true }),
          field("notes", "Catatan", { kind: "textarea" }),
        ],
        mapValues: (v) => ({
          branchId: v.branchId,
          postingDate: v.postingDate,
          notes: v.notes,
          lines: [{ itemId: v.itemId, warehouseId: v.warehouseId, uomId: v.uomId, qty: v.qty, unitCost: v.unitCost }],
        }),
      };
    } : undefined,
    actions: (row) => stockDocActions("/stock-openings", row, canPost, canCancel),
  }} />;
}

export function StockAdjustmentsScreen() {
  const user = useSession();
  const canCreate = has(user, "inventory:create");
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/persediaan/penyesuaian");
  const active = useSearchParams().get("bagian") === "nilai" ? "nilai" : "qty";
  const toolbar = <ScreenTabs path={screen.path} active={active} tabs={[
    { value: "qty", label: "Penyesuaian qty (INV-04)" },
    { value: "nilai", label: "Penyesuaian nilai (INV-21)" },
  ]} />;

  if (active === "nilai") {
    return <ResourceList key="nilai" screen={screen} config={{
      endpoint: "/stock-value-adjustments",
      item: "Penyesuaian nilai stok",
      toolbar,
      detailEndpoint: (r) => idPath("/stock-value-adjustments", r),
      columns: [
        ...pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", reason: "Alasan" }),
        statusColumn("status", "Status", docStatuses, ["posted"], ["draft"], ["cancelled"]),
      ],
      details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", reason: "Alasan", status: "Status", lines: "Baris penyesuaian" }),
      filters: [{ key: "branchId", label: "Semua cabang", options: options(user.branches) }],
      create: canCreate ? async () => {
        const [itemsRes, whRes] = await Promise.all([
          api<{ data: Named[] | null }>("/items?itemType=stock&active=true"),
          api<{ data: Named[] | null }>("/warehouses?active=true"),
        ]);
        return {
          title: "Buat penyesuaian nilai stok",
          path: "/stock-value-adjustments",
          fields: [
            field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
            field("postingDate", "Tanggal posting", { kind: "date", required: true }),
            field("itemId", "Barang", { kind: "select", required: true, options: options(itemsRes.data ?? []) }),
            field("warehouseId", "Gudang", { kind: "select", required: true, options: options(whRes.data ?? []) }),
            field("valueDelta", "Selisih nilai (bisa negatif, mis. -5000.00)", { required: true }),
            reason(true),
          ],
          mapValues: (v) => ({
            branchId: v.branchId,
            postingDate: v.postingDate,
            reason: v.reason,
            lines: [{ itemId: v.itemId, warehouseId: v.warehouseId, valueDelta: v.valueDelta }],
          }),
        };
      } : undefined,
      actions: (row) => stockDocActions("/stock-value-adjustments", row, canPost, canCancel),
    }} />;
  }

  return <ResourceList key="qty" screen={screen} config={{
    endpoint: "/stock-adjustments",
    item: "Penyesuaian stok",
    toolbar,
    detailEndpoint: (r) => idPath("/stock-adjustments", r),
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", reason: "Alasan" }),
      statusColumn("status", "Status", docStatuses, ["posted"], ["draft"], ["cancelled"]),
    ],
    details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", reason: "Alasan", status: "Status", lines: "Baris penyesuaian" }),
    filters: [{ key: "branchId", label: "Semua cabang", options: options(user.branches) }],
    create: canCreate ? async () => {
      const [itemsRes, whRes, uomsRes] = await Promise.all([
        api<{ data: Named[] | null }>("/items?itemType=stock&active=true"),
        api<{ data: Named[] | null }>("/warehouses?active=true"),
        api<{ data: Named[] | null }>("/uoms?active=true"),
      ]);
      return {
        title: "Buat penyesuaian qty stok",
        path: "/stock-adjustments",
        fields: [
          field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
          field("postingDate", "Tanggal posting", { kind: "date", required: true }),
          field("itemId", "Barang", { kind: "select", required: true, options: options(itemsRes.data ?? []) }),
          field("warehouseId", "Gudang", { kind: "select", required: true, options: options(whRes.data ?? []) }),
          field("uomId", "Satuan", { kind: "select", required: true, options: options(uomsRes.data ?? []) }),
          field("qtyDelta", "Perubahan qty (mis. -2 atau 5)", { required: true }),
          field("unitCost", "Biaya satuan (opsional saat masuk)", { kind: "decimal" }),
          reason(true),
        ],
        mapValues: (v) => ({
          branchId: v.branchId,
          postingDate: v.postingDate,
          reason: v.reason,
          lines: [{ itemId: v.itemId, warehouseId: v.warehouseId, uomId: v.uomId, qtyDelta: v.qtyDelta, ...(v.unitCost ? { unitCost: v.unitCost } : {}) }],
        }),
      };
    } : undefined,
    actions: (row) => stockDocActions("/stock-adjustments", row, canPost, canCancel),
  }} />;
}

export function StockTransfersScreen() {
  const user = useSession();
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/persediaan/transfer");
  return <ResourceList screen={screen} config={{
    endpoint: "/stock-transfers",
    item: "Transfer stok",
    detailEndpoint: (r) => idPath("/stock-transfers", r),
    columns: [
      ...pairs({ number: "Nomor", fromWarehouseCode: "Asal", toWarehouseCode: "Tujuan", postingDate: "Tanggal" }),
      statusColumn("status", "Status", docStatuses, ["received", "posted"], ["draft", "dispatched", "partially_received"], ["cancelled"]),
    ],
    details: pairs({ number: "Nomor", fromWarehouseCode: "Gudang asal", toWarehouseCode: "Gudang tujuan", postingDate: "Tanggal", status: "Status", lines: "Baris transfer" }),
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "status", label: "Semua status", options: choices(docStatuses) },
    ],
    actions: (row) => {
      const status = str(row, "status");
      const version = row.version;
      const list = [];
      if (status === "draft" && canPost) {
        list.push({
          label: "Kirim ke transit",
          edit: () => ({
            title: `Kirim transfer ${str(row, "number") || row.id}`,
            description: "Stok akan berkurang dari gudang asal dan masuk gudang transit cabang tujuan.",
            label: "Kirim",
            path: `${idPath("/stock-transfers", row)}/dispatch`,
            idempotent: true, versioned: true, extra: { version }, fields: [],
          }),
        });
      }
      if ((status === "dispatched" || status === "partially_received") && canPost) {
        list.push({
          label: "Selesaikan selisih",
          edit: () => ({
            title: `Selesaikan selisih ${str(row, "number") || row.id}`,
            path: `${idPath("/stock-transfers", row)}/resolve-variance`,
            idempotent: true, versioned: true, extra: { version },
            fields: [
              field("resolution", "Tindakan", {
                kind: "select", required: true,
                options: [
                  { value: "receive_later", label: "Terima susulan" },
                  { value: "return_to_source", label: "Kembalikan ke asal" },
                  { value: "write_off_loss", label: "Jadikan rugi" },
                ],
              }),
              reason(true),
            ],
          }),
        });
      }
      if (status !== "cancelled" && status !== "received" && canCancel) {
        list.push({
          label: "Batalkan",
          edit: () => ({
            title: `Batalkan transfer ${str(row, "number") || row.id}`,
            path: `${idPath("/stock-transfers", row)}/cancel`,
            idempotent: true, versioned: true, extra: { version }, fields: [reason(true)],
          }),
        });
      }
      return list;
    },
  }} />;
}

export function StockCountsScreen() {
  const user = useSession();
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/persediaan/opname");
  return <ResourceList screen={screen} config={{
    endpoint: "/stock-counts",
    item: "Stok opname",
    detailEndpoint: (r) => idPath("/stock-counts", r),
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", warehouseCode: "Gudang", postingDate: "Tanggal" }),
      statusColumn("status", "Status", docStatuses, ["posted"], ["draft"], ["cancelled"]),
    ],
    details: pairs({ number: "Nomor", branchName: "Cabang", warehouseCode: "Gudang", postingDate: "Tanggal", status: "Status", lines: "Baris hitung" }),
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "status", label: "Semua status", options: choices(docStatuses) },
    ],
    actions: (row) => stockDocActions("/stock-counts", row, canPost, canCancel),
  }} />;
}

export function StockCardScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const screen = findScreen("/persediaan/kartu-stok");
  return <ResourceList screen={screen} config={{
    endpoint: "/inventory/card",
    item: "Kartu stok",
    columns: [
      ...pairs({ postingDate: "Tanggal", docNumber: "Dokumen", warehouseCode: "Gudang", itemSku: "SKU" }),
      { key: "qtyDelta", label: "Mutasi qty", numeric: true, render: (r: Row) => formatDecimal(str(r, "qtyDelta") || "0") },
      ...(canCost ? [
        { key: "unitCost", label: "Biaya satuan", numeric: true, render: (r: Row) => r.unitCost !== undefined ? formatDecimal(str(r, "unitCost")) : "—" },
        { key: "valueDelta", label: "Mutasi nilai", numeric: true, render: (r: Row) => r.valueDelta !== undefined ? formatDecimal(str(r, "valueDelta")) : "—" },
      ] : []),
    ],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "itemId", label: "ID barang" },
      { key: "fromDate", label: "Dari tanggal" },
      { key: "toDate", label: "Sampai tanggal" },
    ],
  }} />;
}

export function StockValuationReportScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const screen = findScreen("/persediaan/laporan-stok");
  return <ResourceList screen={screen} config={{
    endpoint: "/reports/stock-valuation",
    item: "Laporan stok & nilai",
    read: (result) => {
      const payload = result as { data?: Row[] | { rows?: Row[] }; rows?: Row[] };
      if (Array.isArray(payload.data)) return { rows: payload.data };
      if (Array.isArray(payload.rows)) return { rows: payload.rows };
      if (payload.data && Array.isArray(payload.data.rows)) return { rows: payload.data.rows };
      return { rows: [] };
    },
    columns: [
      ...pairs({ itemSku: "SKU", itemName: "Barang", warehouseCode: "Gudang" }),
      { key: "qty", label: "Qty", numeric: true, render: (r: Row) => formatDecimal(str(r, "qty") || "0") },
      ...(canCost ? [
        { key: "avgCost", label: "HPP rata-rata", numeric: true, render: (r: Row) => r.avgCost !== undefined ? formatDecimal(str(r, "avgCost")) : "—" },
        { key: "value", label: "Nilai", numeric: true, render: (r: Row) => r.value !== undefined ? formatDecimal(str(r, "value")) : "—" },
      ] : []),
    ],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "asOfDate", label: "Per tanggal (YYYY-MM-DD)" },
    ],
    headerAction: (query) => <>
      <a className="button outline" href={`/api/reports/stock-valuation/export${query.size ? `?${query}` : ""}`} download>
        <Download /> Ekspor CSV
      </a>
      <a className="button outline" href={`/api/reports/stock-valuation/print${query.size ? `?${query}` : ""}`} target="_blank" rel="noopener noreferrer">
        <Printer /> Cetak
      </a>
    </>,
  }} />;
}
