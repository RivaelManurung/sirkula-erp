"use client";

import { useSearchParams } from "next/navigation";
import { Download, Printer } from "lucide-react";
import { api, apiAll, has, type Named } from "@/lib/api";
import { compareDecimal, formatDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { choices, field, idPath, options, pairs, q, reason, statusColumn } from "@/lib/screen-fields";
import { ResourceList, str, type Action, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { ScreenTabs } from "@/features/admin";
import { useAll, type AnyRow } from "@/lib/use-all";
import { CountEntry, ReceiveLines, StockDocLines } from "./stock-lines";
import { countLine, countPayload, parseQtyInput, receivePayload, remainingBaseQty, type TransferLine } from "./stock-model";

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

const linesDetail = (label: string) => ({ key: "lines", label, render: (row: Row) => <StockDocLines lines={row.lines} /> });

const countStatuses = { draft: "Draft", counting: "Sedang dihitung", reviewed: "Sudah ditinjau", posted: "Terposting", cancelled: "Dibatalkan" };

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
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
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
      searchKeys: ["serialNo", "itemSku", "itemName"],
      filters: [
        q("Cari nomor seri"),
        { key: "qualityStatus", label: "Semua mutu", options: choices(qualityStatuses), server: true },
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
      { key: "qualityStatus", label: "Semua mutu", options: choices(qualityStatuses), server: true },
      { key: "fefo", label: "Urutan FEFO", options: [{ value: "true", label: "FEFO (ED terdekat)" }], server: true },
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

const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Jakarta" }).format(new Date());

async function loadTransfer(row: Row) {
  const [{ data }, items] = await Promise.all([
    api<{ data: { version: number; lines: TransferLine[] } }>(idPath("/stock-transfers", row)),
    apiAll<AnyRow>("/items"),
  ]);
  return { doc: data, items: items.data };
}

function stockDocActions(basePath: string, row: Row, canPost: boolean, canCancel: boolean) {
  const status = str(row, "status");
  const version = row.version;
  const actions: Action[] = [];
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
    details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", status: "Status", notes: "Catatan" }).concat(linesDetail("Baris stok")),
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "status", label: "Semua status", options: choices(docStatuses), server: true },
    ],
    create: canCreate ? async () => {
      const [itemsRes, whRes, uomsRes] = await Promise.all([
        apiAll<Named>("/items?itemType=stock&active=true"),
        apiAll<Named>("/warehouses?active=true"),
        apiAll<Named>("/uoms?active=true"),
      ]);
      return {
        title: "Buat draft saldo awal stok",
        path: "/stock-openings",
        fields: [
          field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
          field("postingDate", "Tanggal posting", { kind: "date", required: true }),
          field("itemId", "Barang", { kind: "select", required: true, options: options(itemsRes.data) }),
          field("warehouseId", "Gudang", { kind: "select", required: true, options: options(whRes.data) }),
          field("uomId", "Satuan", { kind: "select", required: true, options: options(uomsRes.data) }),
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
      details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", reason: "Alasan", status: "Status" }).concat(linesDetail("Baris penyesuaian")),
      filters: [{ key: "branchId", label: "Semua cabang", options: options(user.branches), server: true }],
      create: canCreate ? async () => {
        const [itemsRes, whRes] = await Promise.all([
          apiAll<Named>("/items?itemType=stock&active=true"),
          apiAll<Named>("/warehouses?active=true"),
        ]);
        return {
          title: "Buat penyesuaian nilai stok",
          path: "/stock-value-adjustments",
          fields: [
            field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
            field("postingDate", "Tanggal posting", { kind: "date", required: true }),
            field("itemId", "Barang", { kind: "select", required: true, options: options(itemsRes.data) }),
            field("warehouseId", "Gudang", { kind: "select", required: true, options: options(whRes.data) }),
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
    details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", reason: "Alasan", status: "Status" }).concat(linesDetail("Baris penyesuaian")),
    filters: [{ key: "branchId", label: "Semua cabang", options: options(user.branches), server: true }],
    create: canCreate ? async () => {
      const [itemsRes, whRes, uomsRes] = await Promise.all([
        apiAll<Named>("/items?itemType=stock&active=true"),
        apiAll<Named>("/warehouses?active=true"),
        apiAll<Named>("/uoms?active=true"),
      ]);
      return {
        title: "Buat penyesuaian qty stok",
        path: "/stock-adjustments",
        fields: [
          field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
          field("postingDate", "Tanggal posting", { kind: "date", required: true }),
          field("itemId", "Barang", { kind: "select", required: true, options: options(itemsRes.data) }),
          field("warehouseId", "Gudang", { kind: "select", required: true, options: options(whRes.data) }),
          field("uomId", "Satuan", { kind: "select", required: true, options: options(uomsRes.data) }),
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
    details: pairs({ number: "Nomor", fromWarehouseCode: "Gudang asal", toWarehouseCode: "Gudang tujuan", postingDate: "Tanggal", status: "Status" }).concat(linesDetail("Baris transfer")),
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "status", label: "Semua status", options: choices(docStatuses), server: true },
    ],
    actions: (row) => {
      const status = str(row, "status");
      const version = row.version;
      const list: Action[] = [];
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
          label: "Terima barang",
          edit: async () => {
            const { doc, items } = await loadTransfer(row);
            return {
              title: `Terima transfer ${str(row, "number")}`.trim(),
              label: "Terima",
              path: `${idPath("/stock-transfers", row)}/receive`,
              idempotent: true, versioned: true, extra: { version: doc.version },
              fields: [
                field("postingDate", "Tanggal terima", { kind: "date", required: true, value: today() }),
                field("lines", "Baris diterima", { render: () => <ReceiveLines name="lines" lines={doc.lines} items={items} /> }),
              ],
              mapValues: (v) => ({ postingDate: v.postingDate, lines: receivePayload(doc.lines, JSON.parse(String(v.lines))) }),
            };
          },
        }, {
          label: "Selesaikan selisih",
          edit: async () => {
            const { doc, items } = await loadTransfer(row);
            const names = new Map(items.map((item) => [item.id, `${item.sku} — ${item.name}`]));
            return {
              title: `Selesaikan selisih ${str(row, "number")}`.trim(),
              description: "Barang berbatch hanya dapat dikembalikan atau dirugikan sebesar seluruh qty yang dikirim.",
              path: `${idPath("/stock-transfers", row)}/resolve-variance`,
              idempotent: true, versioned: true, extra: { version: doc.version },
              fields: [
                field("action", "Tindakan", {
                  kind: "select", required: true,
                  options: [
                    { value: "receive_later", label: "Terima susulan" },
                    { value: "return_to_source", label: "Kembalikan ke asal" },
                    { value: "write_off_loss", label: "Jadikan rugi" },
                  ],
                }),
                field("lineId", "Baris barang", {
                  kind: "select", required: true,
                  options: doc.lines.filter((line) => compareDecimal(remainingBaseQty(line), "0") > 0)
                    .map((line) => ({ value: line.id, label: `${names.get(line.itemId) ?? "Barang"} — sisa ${formatDecimal(remainingBaseQty(line))}` })),
                }),
                field("qty", "Qty diselesaikan (satuan dasar)", { required: true }),
                field("postingDate", "Tanggal", { kind: "date", required: true, value: today() }),
                reason(true),
              ],
              mapValues: (v) => ({
                action: v.action, lineId: v.lineId, qty: parseQtyInput(String(v.qty), "Qty diselesaikan"),
                postingDate: v.postingDate, reason: v.reason,
              }),
            };
          },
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

const countDocFields = (row?: Record<string, unknown>) => [
  field("postingDate", "Tanggal posting", { kind: "date", required: true, value: String(row?.postingDate ?? today()) }),
  field("isBlind", "Hitung buta (saldo sistem disembunyikan)", { kind: "check", value: row?.isBlind === true }),
  field("notes", "Catatan", { kind: "textarea", value: String(row?.notes ?? "") }),
];

async function countLookups() {
  const [items, warehouses] = await Promise.all([
    apiAll<AnyRow>("/items?itemType=stock"),
    apiAll<AnyRow>("/warehouses?active=true"),
  ]);
  return { items: items.data, warehouses: warehouses.data };
}

export function StockCountsScreen() {
  const user = useSession();
  const canCreate = has(user, "inventory:create");
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/persediaan/opname");
  return <ResourceList screen={screen} config={{
    endpoint: "/stock-counts",
    item: "Stok opname",
    detailEndpoint: (r) => idPath("/stock-counts", r),
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", warehouseCode: "Gudang", postingDate: "Tanggal" }),
      statusColumn("status", "Status", countStatuses, ["posted"], ["draft", "counting", "reviewed"], ["cancelled"]),
    ],
    details: pairs({ number: "Nomor", branchName: "Cabang", warehouseCode: "Gudang", postingDate: "Tanggal", status: "Status", notes: "Catatan" }).concat(linesDetail("Baris hitung")),
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "status", label: "Semua status", options: choices(countStatuses), server: true },
    ],
    create: canCreate ? async () => {
      const { items, warehouses } = await countLookups();
      return {
        title: "Buat draft stok opname",
        path: "/stock-counts",
        fields: [
          ...countDocFields(),
          field("entry", "Baris hitung", { render: () => <CountEntry name="entry" items={items} warehouses={warehouses} /> }),
        ],
        mapValues: (v) => {
          const entry = JSON.parse(String(v.entry));
          if (!entry.warehouseId) throw new Error("Pilih gudang yang dihitung.");
          return {
            warehouseId: entry.warehouseId, docDate: v.postingDate, postingDate: v.postingDate,
            isBlind: v.isBlind, notes: v.notes || null, lines: countPayload(entry.lines, new Date().toISOString()),
          };
        },
      };
    } : undefined,
    actions: (row) => {
      const open = ["draft", "counting", "reviewed"].includes(str(row, "status"));
      const list = stockDocActions("/stock-counts", open ? { ...row, status: "draft" } : row, canPost, canCancel);
      if (open && canCreate) list.unshift({
        label: "Isi hitungan",
        edit: async () => {
          const [{ data: doc }, { items, warehouses }] = await Promise.all([
            api<{ data: Row }>(idPath("/stock-counts", row)), countLookups(),
          ]);
          const initial = ((doc.lines ?? []) as Record<string, string | null>[]).map((line, index) => countLine(line, String(index)));
          return {
            title: `Isi hitungan ${str(row, "number")}`.trim(),
            path: idPath("/stock-counts", row),
            method: "PUT" as const,
            versioned: true,
            extra: { version: doc.version },
            fields: [
              ...countDocFields(doc),
              field("entry", "Baris hitung", { render: () => <CountEntry name="entry" items={items} warehouses={warehouses} fixedWarehouseId={String(doc.warehouseId)} initial={initial} /> }),
            ],
            mapValues: (v) => ({
              warehouseId: doc.warehouseId, docDate: doc.docDate, postingDate: v.postingDate, isBlind: v.isBlind,
              notes: v.notes || null, lines: countPayload(JSON.parse(String(v.entry)).lines, new Date().toISOString()),
            }),
          };
        },
      });
      return list;
    },
  }} />;
}

export function StockCardScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const screen = findScreen("/persediaan/kartu-stok");
  const items = useAll("/items?itemType=stock");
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
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "itemId", label: "Semua barang", server: true, options: (items ?? []).map((item) => ({ value: item.id, label: `${item.sku} — ${item.name}` })) },
      { key: "fromDate", label: "Dari tanggal", server: true },
      { key: "toDate", label: "Sampai tanggal", server: true },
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
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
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
