"use client";

import { str, type Action, type Edit, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { showDate } from "@/lib/business-date";
import { has } from "@/lib/api";
import { addDecimal, compareDecimal, formatDecimal, subDecimal } from "@/lib/decimal";
import { choices, dateColumn, pairs, q, reason } from "@/lib/screen-fields";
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
  const canReturn = has(user, ["production:post", "mfg_subcontract:post"]);
  const canCreate = has(user, "production:create");
  const canCancelReceipt = has(user, ["production:cancel", "mfg_subcontract:cancel"]);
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

  async function send(row: Row): Promise<Edit> {
    const materials = childrenOf(row, "materials");
    const itemPicks = picks(materials.map((item) => ({ ...item, id: str(item, "itemId") })), itemLabel);
    const batchQuery = new URLSearchParams({
      warehouseId: str(row, "sourceWarehouseId"), branchId: str(row, "branchId"), fefo: "true", qualityStatus: "tersedia",
    });
    const batches = has(user, "inventory:view") ? await list("/inventory/batches?" + batchQuery) : [];
    const batchOptions = picks(batches.filter((batch) => itemPicks.some((item) => item.value === batch.itemId) && compareDecimal(str(batch, "qty"), "0") > 0),
      (batch) => [str(batch, "sku"), str(batch, "itemName"), str(batch, "batchNo"), "stok " + formatDecimal(str(batch, "qty"))].filter(Boolean).join(" · "));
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
        batchOptions.length ? repeating("allocations", "Alokasi bahan (urut kedaluwarsa)", [
          { name: "itemId", label: "Bahan", options: itemPicks, required: true },
          { name: "batchId", label: "Batch", options: batchOptions, required: true },
          { name: "baseQty", label: "Kuantitas dalam satuan dasar", kind: "decimal", required: true },
        ]) : batchFields("allocations", "Alokasi bahan", materials),
      ],
      mapValues: ({ materials: data, allocations: raw, ...values }) => {
        const lines = entries(data);
        const chosen = entries(raw);
        for (const allocation of chosen) {
          if (allocation.batchId && !batches.some((batch) => batch.id === allocation.batchId && batch.itemId === allocation.itemId)) {
            throw new Error("Pilih batch yang sesuai dengan bahan.");
          }
        }
        const grouped = allocationsByItem(JSON.stringify(chosen.map((allocation) => ({ ...allocation,
          batchNo: batches.find((batch) => batch.id === allocation.batchId)?.batchNo ?? allocation.batchNo,
        }))));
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

  function remainingMaterial(material: Row) {
    return subDecimal(subDecimal(str(material, "sentQty"), str(material, "consumedQty") || "0", 6),
      str(material, "returnedQty") || "0", 6);
  }

  async function returnMaterials(row: Row, materials: Row[]): Promise<Edit> {
    const batchQuery = new URLSearchParams({ warehouseId: str(row, "vendorWarehouseId"), branchId: str(row, "branchId"), fefo: "true" });
    const batches = has(user, "inventory:view") ? await list("/inventory/batches?" + batchQuery) : [];
    const batchPicks = picks(batches.filter((batch) => materials.some((material) => material.itemId === batch.itemId) && compareDecimal(str(batch, "qty"), "0") > 0),
      (batch) => itemLabel(batch) + " · " + str(batch, "batchNo"));
    const picksByItem = picks(materials.map((material) => ({ ...material, id: str(material, "itemId") })),
      (material) => `${itemLabel(material)} (sisa ${formatDecimal(remainingMaterial(material))})`);
    return {
      title: "Kembalikan bahan subkontrak", label: "Posting pengembalian", idempotent: true,
      path: rowPath(endpoint, row.id) + "/return-materials",
      description: "Bahan yang belum dikonsumsi akan kembali ke gudang bahan.",
      successMessage: "Pengembalian bahan diposting.",
      fields: [
        postingDate(), notes,
        repeating("lines", "Bahan dikembalikan", [
          { name: "itemId", label: "Bahan", options: picksByItem, required: true },
          { name: "qty", label: "Kuantitas", kind: "decimal", required: true },
          ...(batchPicks.length ? [{ name: "batchId", label: "Batch", options: batchPicks }] : []),
        ], { minimum: 1 }),
      ],
      mapValues: ({ lines, ...values }) => {
        const totals = new Map<string, string>();
        const parsed = entries(lines).map((line) => {
          const itemId = String(line.itemId);
          const material = materials.find((entry) => entry.itemId === itemId);
          const quantity = decimal(line.qty, "Kuantitas dikembalikan");
          const total = addDecimal(totals.get(itemId) || "0", quantity, 6);
          if (!material || compareDecimal(quantity, "0") <= 0 || compareDecimal(total, remainingMaterial(material)) > 0) {
            throw new Error("Total kuantitas pengembalian harus lebih dari nol dan tidak boleh melebihi sisa bahan.");
          }
          const batch = batches.find((entry) => entry.id === line.batchId);
          if (line.batchId && batch?.itemId !== itemId) throw new Error("Pilih batch untuk bahan pada baris yang sama.");
          totals.set(itemId, total);
          return { itemId, qty: quantity, batchId: line.batchId || undefined };
        });
        return { ...values, lines: parsed };
      },
    };
  }

  function cancelReceipt(row: Row, receipt?: Row): Edit {
    const label = receipt ? str(receipt, "docNumber") || str(receipt, "docNo") || showDate(str(receipt, "postingDate")) : "terakhir";
    return {
      title: "Batalkan penerimaan subkontrak", label: "Batalkan penerimaan", idempotent: true,
      path: rowPath(endpoint, row.id) + "/cancel-receipt",
      description: `Penerimaan ${label === "—" ? "terakhir" : label} akan dibalik beserta stok dan jurnalnya.`,
      fields: [reason(true)],
      extra: receipt?.movementId ? { movementId: receipt.movementId } : undefined,
      successMessage: "Penerimaan subkontrak dibatalkan.",
    };
  }

  const actions = (row: Row): Action[] => {
    const remaining = childrenOf(row, "materials").filter((material) => compareDecimal(remainingMaterial(material), "0") > 0);
    const receipts = childrenOf(row, "receipts");
    const latest = receipts.filter((receipt) => !receipt.cancelled && receipt.status !== "cancelled" && (receipt.receiptId || receipt.id))
      .sort((a, b) => str(b, "createdAt").localeCompare(str(a, "createdAt")))[0];
    return [
      ...(canPost && (row.status === "draft" || (row.status === "sent" && childrenOf(row, "materials").some((material) =>
        compareDecimal(str(material, "sentQty"), str(material, "plannedQty")) < 0))) ? [{ label: "Kirim bahan", edit: () => send(row) }] : []),
      ...(canPost && ["sent", "partial"].includes(str(row, "status")) ? [{ label: "Terima hasil", edit: () => receive(row) }] : []),
      ...(canReturn && ["sent", "partial", "received"].includes(str(row, "status")) && remaining.length
        ? [{ label: "Kembalikan bahan", edit: () => returnMaterials(row, remaining) }] : []),
      ...(canCancelReceipt && compareDecimal(str(row, "receivedOutputQty"), "0") > 0 ? [{ label: "Batalkan penerimaan", edit: () => cancelReceipt(row, latest) }] : []),
      ...(canCancel && row.status === "draft" ? [{ label: "Batalkan", edit: () => cancel("Batalkan order subkontrak",
        rowPath(endpoint, row.id) + "/cancel", "Order draft akan ditandai batal.", false, row.version) }] : []),
    ];
  };

  return <ProductionList path="/production/subcontract-orders" config={{
    endpoint, item: "order subkontrak", columns, filters: [q("Cari nomor atau pemasok"), { key: "status", label: "Status",
      options: choices({ draft: "Draft", sent: "Dikirim", partial: "Sebagian", received: "Diterima", closed: "Ditutup", cancelled: "Dibatalkan" }) }],
    details: [...columns, ...pairs({ branchName: "Cabang", notes: "Catatan" }), dateColumn("postingDate", "Tanggal posting"),
      ...(canCost ? [money("serviceFee", "Biaya jasa"), money("materialCostSent", "Biaya bahan dikirim"), money("totalReceivedCost", "Nilai hasil diterima")] : []),
      arrayTable("Bahan", "materials", [...pairs({ itemSku: "SKU", itemName: "Bahan" }), qty("plannedQty", "Rencana"), qty("sentQty", "Dikirim"), qty("consumedQty", "Dikonsumsi"), qty("returnedQty", "Dikembalikan"),
        ...(canCost ? [money("sentCost", "Biaya bahan")] : [])])],
    linkableDetail: true, detailEndpoint: (row) => rowPath(endpoint, row.id), create: canCreate ? create : undefined, actions,
  }} />;
}
