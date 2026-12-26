"use client";

import { str, type Action, type Edit, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { compareDecimal, formatDecimal, subDecimal } from "@/lib/decimal";
import { choices, dateColumn, pairs, q } from "@/lib/screen-fields";
import { allocations, allocationsByItem, batchFields, cancel } from "./orders";
import {
  amountField, arrayTable, byBranch, childrenOf, decimal, docLabel, entries, itemLabel, itemOptions,
  list, mfg, money, notes, pick, picks, postingDate, ProductionList, qty, repeating, rowPath, status, warehouseOptions,
} from "./shared";

const endpoint = mfg + "/subcontract-orders";

export function SubcontractScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const canPost = has(user, "production:post");
  const canCreate = has(user, "production:create");
  const canCancel = has(user, "production:cancel");
  const columns = [{ key: "docNo", label: "Nomor", render: (row: Row) => docLabel(row) },
    ...pairs({ vendorName: "Pemasok", outputItemSku: "SKU hasil", outputItemName: "Barang jadi" }),
    qty("plannedOutputQty", "Rencana"), qty("receivedOutputQty", "Diterima"), status];

  async function create(): Promise<Edit> {
    const [vendors, items, warehouses, uoms] = await Promise.all([
      list("/parties"), itemOptions(), warehouseOptions(), list("/uoms?active=true"),
    ]);
    const warehousePicks = picks(warehouses);
    return {
      title: "Tambah order subkontrak", path: endpoint,
      fields: [
        pick("branchId", "Cabang", picks(user.branches), user.branches.length === 1 ? user.branches[0].id : ""),
        pick("vendorId", "Pemasok", picks(vendors.filter((vendor) => vendor.isSupplier))),
        pick("outputItemId", "Barang hasil", picks(items)),
        amountField("plannedOutputQty", "Kuantitas rencana"),
        pick("sourceWarehouseId", "Gudang bahan", warehousePicks), pick("vendorWarehouseId", "Gudang pemasok", warehousePicks),
        pick("targetWarehouseId", "Gudang hasil", warehousePicks), amountField("serviceFee", "Biaya jasa (Rp)", "0"),
        postingDate(), notes,
        repeating("materials", "Bahan", [
          { name: "itemId", label: "Barang", options: picks(items), required: true },
          { name: "uomId", label: "Satuan", options: picks(uoms), required: true },
          { name: "plannedQty", label: "Kuantitas rencana", kind: "decimal", required: true },
        ], { minimum: 1 }),
      ],
      mapValues: (values) => {
        const locations = byBranch(warehouses, String(values.branchId));
        const selected = [values.sourceWarehouseId, values.vendorWarehouseId, values.targetWarehouseId];
        if (selected.some((id) => !locations.some((warehouse) => warehouse.id === id))) {
          throw new Error("Pilih gudang dari cabang yang sama.");
        }
        return {
          ...values, plannedOutputQty: decimal(values.plannedOutputQty, "Kuantitas rencana"),
          serviceFee: decimal(values.serviceFee, "Biaya jasa", 2),
          materials: entries(values.materials).map((row) => ({ itemId: row.itemId, uomId: row.uomId,
            plannedQty: decimal(row.plannedQty, "Kuantitas bahan") })),
        };
      },
    };
  }

  function send(row: Row): Edit {
    const materials = childrenOf(row, "materials");
    const itemPicks = picks(materials.map((item) => ({ ...item, id: str(item, "itemId") })), itemLabel);
    return {
      title: "Kirim bahan ke pemasok", path: rowPath(endpoint, row.id) + "/send", label: "Posting pengiriman", idempotent: true,
      description: "Bahan berpindah ke gudang pemasok dan tetap tercatat sebagai stok perusahaan.",
      extra: { version: row.version },
      fields: [
        postingDate(),
        repeating("materials", "Bahan dikirim", [
          { name: "itemId", label: "Bahan", options: itemPicks, required: true },
          { name: "qty", label: "Kuantitas", kind: "decimal", required: true },
        ], { minimum: 1, initial: materials.flatMap((material) => {
          const remaining = subDecimal(str(material, "plannedQty"), str(material, "sentQty"), 6);
          return compareDecimal(remaining, "0") > 0 ? [{ itemId: str(material, "itemId"), qty: formatDecimal(remaining) }] : [];
        }) }),
        batchFields("allocations", "Alokasi bahan", materials),
      ],
      mapValues: ({ materials: data, allocations: raw, ...values }) => {
        const lines = entries(data);
        const grouped = allocationsByItem(raw);
        if (new Set(lines.map((line) => line.itemId)).size !== lines.length || [...grouped.keys()].some((id) => !lines.some((line) => line.itemId === id))) {
          throw new Error("Catat setiap bahan satu kali dan pastikan setiap alokasi memiliki baris pengiriman.");
        }
        return { ...values, materials: lines.map((line) => ({
          itemId: line.itemId, qty: decimal(line.qty, "Kuantitas kirim"), allocations: grouped.get(line.itemId) ?? [],
        })) };
      },
    };
  }

  function receive(row: Row): Edit {
    return {
      title: "Terima hasil subkontrak", path: rowPath(endpoint, row.id) + "/receive", label: "Posting penerimaan", idempotent: true,
      description: "Bahan di gudang pemasok dikonsumsi. Stok hasil bertambah sebesar biaya bahan dan jasa.",
      extra: { version: row.version },
      fields: [
        postingDate(), amountField("receivedQty", "Kuantitas diterima", subDecimal(str(row, "plannedOutputQty"), str(row, "receivedOutputQty"), 6)),
        amountField("serviceFee", "Biaya jasa seluruh pesanan (Rp)", "", false),
        notes, batchFields("allocations", "Alokasi hasil", undefined, true),
      ],
      mapValues: ({ serviceFee, ...values }) => ({
        ...values, receivedQty: decimal(values.receivedQty, "Kuantitas diterima"),
        ...(serviceFee ? { serviceFee: decimal(serviceFee, "Biaya jasa", 2) } : {}),
        allocations: allocations(values.allocations),
      }),
    };
  }

  const actions = (row: Row): Action[] => [
    ...(canPost && (row.status === "draft" || (row.status === "sent" && childrenOf(row, "materials").some((material) =>
      compareDecimal(str(material, "sentQty"), str(material, "plannedQty")) < 0))) ? [{ label: "Kirim bahan", edit: () => send(row) }] : []),
    ...(canPost && ["sent", "partial"].includes(str(row, "status")) ? [{ label: "Terima hasil", edit: () => receive(row) }] : []),
    ...(canCancel && row.status === "draft" ? [{ label: "Batalkan", edit: () => cancel("Batalkan order subkontrak",
      rowPath(endpoint, row.id) + "/cancel", "Order draft akan ditandai batal.", false, row.version) }] : []),
  ];

  return <ProductionList path="/production/subcontract-orders" config={{
    endpoint, item: "order subkontrak", columns, filters: [q("Cari nomor atau pemasok"), { key: "status", label: "Status",
      options: choices({ draft: "Draft", sent: "Dikirim", partial: "Sebagian", received: "Diterima", closed: "Ditutup", cancelled: "Dibatalkan" }) }],
    details: [...columns, ...pairs({ branchName: "Cabang", notes: "Catatan" }), dateColumn("postingDate", "Tanggal posting"),
      ...(canCost ? [money("serviceFee", "Biaya jasa"), money("materialCostSent", "Biaya bahan dikirim"), money("totalReceivedCost", "Nilai hasil diterima")] : []),
      arrayTable("Bahan", "materials", [...pairs({ itemSku: "SKU", itemName: "Bahan" }), qty("plannedQty", "Rencana"), qty("sentQty", "Dikirim"),
        ...(canCost ? [money("sentCost", "Biaya bahan")] : [])])],
    detailEndpoint: (row) => rowPath(endpoint, row.id), create: canCreate ? create : undefined, actions,
  }} />;
}
