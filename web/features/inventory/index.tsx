"use client";

import { today } from "@/lib/business-date";
import Link from "next/link";
import { chainTypeToHref } from "@/lib/purchasing";
import { salesChainTypeToHref } from "@/lib/sales";
import { useSearchParams } from "next/navigation";
import { Download, Printer } from "lucide-react";
import { api, apiAll, has } from "@/lib/api";
import { compareDecimal, formatDecimal, mulDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { choices, dateColumn, documentStatuses, field, idPath, options, pairs, q, reason, statusColumn } from "@/lib/screen-fields";
import { ResourceList, str, type Action, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { ScreenTabs } from "@/features/admin";
import { useAll, type AnyRow } from "@/lib/use-all";
import { CountEntry, ReceiveLines, StockDocLines } from "./stock-lines";
import { stockEditor } from "./stock-editor";
import { countLine, countPayload, parseQtyInput, receivePayload, remainingBaseQty, type TransferLine } from "./stock-model";

function findScreen(path: string) {
  return screens.find((item) => item.path === path)!;
}

const docStatuses = {
  draft: documentStatuses.draft,
  posted: "Diposting",
  cancelled: "Dibatalkan",
  dispatched: "Dikirim",
  partially_received: "Diterima sebagian",
  received: "Diterima penuh",
};

const linesDetail = (label: string) => ({ key: "lines", label, render: (row: Row) => <StockDocLines lines={row.lines} stockCount={label === "Baris hitung"} hideCountBaseline={row.isBlind === true && row.status !== "posted"} /> });

const basicDocStatuses = { draft: documentStatuses.draft, posted: "Diposting", cancelled: "Dibatalkan" };

const qualityStatuses = {
  tersedia: "Tersedia",
  ditahan: "Ditahan",
  ditolak: "Ditolak",
};

export function StockBalancesScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const screen = findScreen("/inventory/stock");
  return <ResourceList screen={screen} config={{
    endpoint: "/inventory/balances",
    exportEntity: "stock_balances",
    item: "Saldo stok",
    columns: [
      ...pairs({ itemSku: "SKU", itemName: "Barang", warehouseName: "Gudang" }),
      { key: "qty", label: "Jumlah", numeric: true, render: (r: Row) => formatDecimal(str(r, "qty") || "0") },
      ...(canCost ? [
        { key: "avgCost", label: "HPP rata-rata", numeric: true, render: (r: Row) => r.avgCost !== undefined ? formatDecimal(mulDecimal(str(r, "avgCost"), "1", 2)) : "—" },
        { key: "value", label: "Nilai stok", numeric: true, render: (r: Row) => r.value !== undefined ? formatDecimal(str(r, "value")) : "—" },
      ] : []),
    ],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
    ],
  }} />;
}

export function BatchSerialScreen() {
  const user = useSession();
  const canPost = has(user, "inventory:post");
  const screen = findScreen("/inventory/batches-serials");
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
        ...pairs({ serialNo: "No. seri", itemSku: "SKU", itemName: "Barang", warehouseName: "Gudang" }),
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
    // satu batch muncul sekali per gudang, jadi id baris harus gabungan keduanya
    enrich: async (rows) => rows.map((r) => ({ ...r, batchId: r.id, id: `${r.id}|${str(r, "warehouseId")}` })),
    columns: [
      ...pairs({ batchNo: "No. batch", itemSku: "SKU", itemName: "Barang", warehouseName: "Gudang" }),
      dateColumn("expiryDate", "Kedaluwarsa"), dateColumn("mfgDate", "Produksi"),
      { key: "qty", label: "Jumlah", numeric: true, render: (r: Row) => formatDecimal(str(r, "qty") || "0") },
      statusColumn("qualityStatus", "Mutu", qualityStatuses, ["tersedia"], ["ditahan"], ["ditolak"]),
    ],
    filters: [
      { key: "qualityStatus", label: "Semua mutu", options: choices(qualityStatuses), server: true },
      { key: "fefo", label: "Urutan kedaluwarsa", options: [{ value: "true", label: "Kedaluwarsa terdekat lebih dulu" }], server: true },
    ],
    actions: (row) => canPost ? [{
      label: "Ubah status mutu",
      edit: () => ({
        title: `Status mutu — ${str(row, "batchNo")}`,
        path: `/inventory/batches/${encodeURIComponent(str(row, "batchId"))}/quality`,
        fields: [
          field("qualityStatus", "Status mutu", { kind: "select", required: true, options: choices(qualityStatuses), value: str(row, "qualityStatus") }),
          reason(true),
        ],
      }),
    }] : [],
  }} />;
}


async function loadTransfer(row: Row) {
  const [{ data }, items, uoms] = await Promise.all([
    api<{ data: { version: number; lines: TransferLine[] } }>(idPath("/stock-transfers", row)),
    apiAll<AnyRow>("/items"),
    apiAll<{ id: string; isIntegerOnly: boolean }>("/uoms"),
  ]);
  const integerUoms = new Set(uoms.data.filter((uom) => uom.isIntegerOnly).map((uom) => uom.id));
  const integerItems = new Set(items.data
    .filter((item) => item.hasSerial === true || integerUoms.has(String(item.baseUomId)))
    .map((item) => item.id));
  return { doc: data, items: items.data, integerItems };
}

function stockDocActions(basePath: string, row: Row, canPost: boolean, canCancel: boolean) {
  const status = str(row, "status");
  const version = row.version;
  const actions: Action[] = [];
  const draftLabel: Record<string, string> = {
    "/stock-openings": "saldo awal stok", "/stock-adjustments": "penyesuaian stok",
    "/stock-value-adjustments": "penyesuaian nilai stok", "/stock-counts": "stok opname",
  };
  if (status === "draft" && canPost) {
    actions.push({
      label: "Posting",
      edit: () => ({
        title: `Posting ${str(row, "number") || draftLabel[basePath] || "dokumen stok"}`,
        description: "Saldo stok dan jurnal terkait akan diperbarui dalam satu transaksi.",
        label: "Posting",
        successMessage: "Dokumen stok diposting.",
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
        title: `Batalkan ${str(row, "number") || "draf stok"}`,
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
  const screen = findScreen("/inventory/opening-stock");
  return <ResourceList screen={screen} config={{
    endpoint: "/stock-openings",
    item: "Saldo awal stok",
    searchKeys: ["number"],
    detailEndpoint: (r) => idPath("/stock-openings", r),
    linkableDetail: true,
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", notes: "Catatan" }), dateColumn("postingDate", "Tanggal posting"),
      statusColumn("status", "Status", docStatuses, ["posted"], ["cancelled"]),
    ],
    details: [...pairs({ number: "Nomor", branchName: "Cabang", notes: "Catatan" }), dateColumn("postingDate", "Tanggal posting"), statusColumn("status", "Status", docStatuses), linesDetail("Baris stok")],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      q("Cari nomor dokumen"),
      { key: "status", label: "Semua status", options: choices(basicDocStatuses), server: true },
    ],
    create: canCreate ? () => stockEditor("opening", "/stock-openings", user) : undefined,
    actions: (row) => [
      ...(canCreate && row.status === "draft" ? [{ label: "Ubah draf", edit: () => stockEditor("opening", "/stock-openings", user, row) }] : []),
      ...stockDocActions("/stock-openings", row, canPost, canCancel),
    ],
  }} />;
}

export function StockAdjustmentsScreen() {
  const user = useSession();
  const canCreate = has(user, "inventory:create");
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/inventory/adjustments");
  const canCost = has(user, "costing:view");
  const active = useSearchParams().get("bagian") === "nilai" && canCost ? "nilai" : "qty";
  const toolbar = canCost && <ScreenTabs path={screen.path} active={active} tabs={[
    { value: "qty", label: "Penyesuaian jumlah" },
    { value: "nilai", label: "Penyesuaian nilai" },
  ]} />;

  if (active === "nilai") {
    return <ResourceList key="nilai" screen={screen} config={{
      endpoint: "/stock-value-adjustments",
      item: "Penyesuaian nilai stok",
    searchKeys: ["number"],
      toolbar,
      detailEndpoint: (r) => idPath("/stock-value-adjustments", r),
    linkableDetail: true,
      columns: [
        ...pairs({ number: "Nomor", branchName: "Cabang", reason: "Alasan" }), dateColumn("postingDate", "Tanggal posting"),
        statusColumn("status", "Status", docStatuses, ["posted"], ["cancelled"]),
      ],
      details: [...pairs({ number: "Nomor", branchName: "Cabang", reason: "Alasan" }), dateColumn("postingDate", "Tanggal posting"), statusColumn("status", "Status", docStatuses), linesDetail("Baris penyesuaian")],
      filters: [{ key: "branchId", label: "Semua cabang", options: options(user.branches), server: true }],
      create: canCreate ? () => stockEditor("value", "/stock-value-adjustments", user) : undefined,
      actions: (row) => [
        ...(canCreate && row.status === "draft" ? [{ label: "Ubah draf", edit: () => stockEditor("value", "/stock-value-adjustments", user, row) }] : []),
        ...stockDocActions("/stock-value-adjustments", row, canPost, canCancel),
      ],
    }} />;
  }

  return <ResourceList key="qty" screen={screen} config={{
    endpoint: "/stock-adjustments",
    item: "Penyesuaian stok",
    searchKeys: ["number"],
    toolbar,
    detailEndpoint: (r) => idPath("/stock-adjustments", r),
    linkableDetail: true,
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", reason: "Alasan" }), dateColumn("postingDate", "Tanggal posting"),
      statusColumn("status", "Status", docStatuses, ["posted"], ["cancelled"]),
    ],
    details: [...pairs({ number: "Nomor", branchName: "Cabang", reason: "Alasan" }), dateColumn("postingDate", "Tanggal posting"), statusColumn("status", "Status", docStatuses), linesDetail("Baris penyesuaian")],
    filters: [q("Cari nomor dokumen"), { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true }],
    create: canCreate ? () => stockEditor("adjustment", "/stock-adjustments", user) : undefined,
    actions: (row) => [
      ...(canCreate && row.status === "draft" ? [{ label: "Ubah draf", edit: () => stockEditor("adjustment", "/stock-adjustments", user, row) }] : []),
      ...stockDocActions("/stock-adjustments", row, canPost, canCancel),
    ],
  }} />;
}

export function StockTransfersScreen() {
  const user = useSession();
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/inventory/transfers");
  const warehouses = useAll("/warehouses");
  const transferStatus = statusColumn("status", "Status", { ...docStatuses, resolved: "Selesai dengan selisih" },
    ["received", "posted", "resolved"], ["cancelled"], ["dispatched", "partially_received"]);
  const statusView = { ...transferStatus, render: (row: Row) => transferStatus.render?.(
    row.status === "received" && (row.hasVariance === true || (row.hasVariance == null && Array.isArray(row.lines) && row.lines.some((line) => compareDecimal(String(line.resolvedBaseQty ?? "0"), "0") > 0)))
      ? { ...row, status: "resolved" } : row,
  ) };
  const canCreate = has(user, "inventory:create");
  return <ResourceList screen={screen} config={{
    endpoint: "/stock-transfers",
    item: "Transfer stok",
    create: canCreate ? () => stockEditor("transfer", "/stock-transfers", user) : undefined,
    detailEndpoint: (r) => idPath("/stock-transfers", r),
    linkableDetail: true,
    columns: [
      ...pairs({ number: "Nomor", fromWarehouseName: "Gudang asal", toWarehouseName: "Gudang tujuan" }), dateColumn("postingDate", "Tanggal"),
      statusView,
    ],
    details: [...pairs({ number: "Nomor", fromWarehouseName: "Gudang asal", toWarehouseName: "Gudang tujuan" }), dateColumn("postingDate", "Tanggal posting"), statusView, linesDetail("Baris transfer")],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "status", label: "Semua status", options: choices(docStatuses), server: true },
      { key: "toWarehouseCode", label: "Gudang tujuan", options: (warehouses ?? []).map((warehouse) => ({
        value: str(warehouse, "code"), label: str(warehouse, "name"),
      })) },
    ],
    actions: (row) => {
      const status = str(row, "status");
      const version = row.version;
      const list: Action[] = [];
      if (status === "draft" && canCreate) list.push({ label: "Ubah draf", edit: () => stockEditor("transfer", "/stock-transfers", user, row) });
      if (status === "draft" && canPost) {
        list.push({
          label: "Kirim ke transit",
          edit: () => ({
            title: str(row, "number") ? `Kirim ${str(row, "number")}` : "Kirim transfer ke transit",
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
            const { doc, items, integerItems } = await loadTransfer(row);
            return {
              title: `Terima transfer ${str(row, "number")}`.trim(),
              label: "Terima",
              path: `${idPath("/stock-transfers", row)}/receive`,
              idempotent: true, versioned: true, extra: { version: doc.version },
              fields: [
                field("postingDate", "Tanggal terima", { kind: "date", required: true, value: today() }),
                field("lines", "Baris diterima", { render: () => <ReceiveLines name="lines" lines={doc.lines} items={items} /> }),
              ],
              mapValues: (v) => ({ postingDate: v.postingDate, lines: receivePayload(doc.lines, JSON.parse(String(v.lines)), integerItems) }),
            };
          },
        }, {
          label: "Selesaikan selisih",
          edit: async () => {
            const { doc, items, integerItems } = await loadTransfer(row);
            const names = new Map(items.map((item) => [item.id, `${item.sku} — ${item.name}`]));
            const lines = doc.lines.filter((line) => compareDecimal(remainingBaseQty(line), "0") > 0);
            return {
              title: `Selesaikan selisih ${str(row, "number")}`.trim(),
              description: "Barang berbatch hanya dapat dikembalikan atau dirugikan sebesar seluruh jumlah yang dikirim.",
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
                  options: lines
                    .map((line) => ({ value: line.id, label: `${names.get(line.itemId) ?? "Barang"} — sisa ${formatDecimal(remainingBaseQty(line))}` })),
                }),
                field("qty", "Jumlah diselesaikan (satuan dasar)", { required: true }),
                field("postingDate", "Tanggal", { kind: "date", required: true, value: today() }),
                reason(true),
              ],
              mapValues: (v) => {
                const line = lines.find((entry) => entry.id === v.lineId);
                if (!line) throw new Error("Pilih baris barang yang masih dalam perjalanan.");
                return {
                  action: v.action, lineId: line.id,
                  qty: parseQtyInput(String(v.qty), "Jumlah diselesaikan", integerItems.has(line.itemId)),
                  postingDate: v.postingDate, reason: v.reason,
                };
              },
            };
          },
        });
      }
      if (status !== "cancelled" && status !== "received" && canCancel) {
        list.push({
          label: "Batalkan",
          edit: () => ({
            title: `Batalkan transfer ${str(row, "number") || "draf stok"}`,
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
    apiAll<AnyRow>("/items?itemType=stock&active=true"),
    apiAll<AnyRow>("/warehouses?active=true"),
  ]);
  return { items: items.data, warehouses: warehouses.data.filter((warehouse) => warehouse.active !== false && warehouse.type !== "transit") };
}

export function StockCountsScreen() {
  const user = useSession();
  const canCreate = has(user, "inventory:create");
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");
  const screen = findScreen("/inventory/stock-counts");
  return <ResourceList screen={screen} config={{
    endpoint: "/stock-counts",
    item: "Stok opname",
    searchKeys: ["number"],
    detailEndpoint: (r) => idPath("/stock-counts", r),
    linkableDetail: true,
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", warehouseName: "Gudang" }), dateColumn("postingDate", "Tanggal"),
      statusColumn("status", "Status", basicDocStatuses, ["posted"], ["cancelled"], ["counting", "reviewed"]),
    ],
    details: [...pairs({ number: "Nomor", branchName: "Cabang", warehouseName: "Gudang", notes: "Catatan" }), dateColumn("postingDate", "Tanggal posting"), statusColumn("status", "Status", basicDocStatuses), linesDetail("Baris hitung")],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      q("Cari nomor dokumen"),
      { key: "status", label: "Semua status", options: choices(basicDocStatuses), server: true },
    ],
    create: canCreate ? async () => {
      const { items, warehouses } = await countLookups();
      return {
        title: "Buat draf stok opname",
        dialogSize: "wide",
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
      const open = ["counting", "reviewed"].includes(str(row, "status"));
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
  const warehouses = useAll("/warehouses");
  const canCost = has(user, "costing:view");
  const screen = findScreen("/inventory/stock-card");
  const items = useAll("/items?itemType=stock");
  return <ResourceList screen={screen} config={{
    endpoint: "/inventory/card",
    item: "Kartu stok",
    columns: [
      dateColumn("postingDate", "Tanggal"),
      { key: "docNumber", label: "Dokumen", render: (row: Row) => {
        const id = encodeURIComponent(str(row, "sourceId"));
        const type = str(row, "sourceType").replace(/_(CANCEL|INSPECT)$/, "").toUpperCase();
        const routes: Record<string, string> = {
          STOCK_OPENING: "/inventory/opening-stock", STOCK_ADJUSTMENT: "/inventory/adjustments",
          STOCK_TRANSFER: "/inventory/transfers", STOCK_COUNT: "/inventory/stock-counts",
        };
        const number = str(row, "docNumber");
        const href = id && (routes[type] ? `${routes[type]}?document=${id}` :
          chainTypeToHref(type.toLowerCase(), str(row, "sourceId")) || salesChainTypeToHref(type.toLowerCase(), str(row, "sourceId")));
        return number && href ? <Link href={href}>{number}</Link> : number || "—";
      } },
      { key: "warehouseCode", label: "Gudang", render: (row: Row) => {
        const warehouse = warehouses?.find((entry) => entry.code === row.warehouseCode);
        return warehouse ? str(warehouse, "name") : str(row, "warehouseCode") || "—";
      } },
      ...pairs({ itemSku: "SKU" }),
      { key: "runningQty", label: "Saldo", numeric: true, render: (r: Row) => formatDecimal(str(r, "runningQty") || "0") },
      { key: "qtyDelta", label: "Mutasi jumlah", numeric: true, render: (r: Row) => formatDecimal(str(r, "qtyDelta") || "0") },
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
  const screen = findScreen("/inventory/stock-reports");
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
      ...pairs({ itemSku: "SKU", itemName: "Barang", warehouseName: "Gudang" }),
      { key: "qty", label: "Jumlah", numeric: true, render: (r: Row) => formatDecimal(str(r, "qty") || "0") },
      ...(canCost ? [
        { key: "avgCost", label: "HPP rata-rata", numeric: true, render: (r: Row) => r.avgCost !== undefined ? formatDecimal(mulDecimal(str(r, "avgCost"), "1", 2)) : "—" },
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
