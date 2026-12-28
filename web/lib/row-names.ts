import { apiAll } from "./api";
import type { Row } from "@/components/resource-list";

// Sebagian endpoint hanya mengirim ID. Lengkapi nama di sini agar layar tidak menampilkan ID atau kolom kosong.

type Named = { id: string; code?: string; name?: string; sku?: string };

const sources: Record<string, string> = {
  warehouses: "/warehouses",
  items: "/items",
  accounts: "/accounts",
};

async function lookup(key: keyof typeof sources) {
  try {
    const { data } = await apiAll<Named>(sources[key]);
    return new Map(data.map((item) => [item.id, item]));
  } catch {
    // Tanpa hak baca, kolomnya tetap "—".
    return new Map<string, Named>();
  }
}

const sourceTypes: Record<string, string> = {
  STOCK_OPENING: "Saldo awal", stock_opening: "Saldo awal", goods_receipt: "Penerimaan barang",
  purchase_return: "Retur pembelian", stock_transfer: "Transfer stok", stock_adjustment: "Penyesuaian stok",
  stock_count: "Stok opname", vendor_bill: "Tagihan pemasok", payment: "Pembayaran",
  cash_transaction: "Transaksi kas", cash_transfer: "Transfer kas", sales_invoice: "Faktur penjualan",
  delivery: "Pengiriman", sales_return: "Retur penjualan",
};

export async function completeRows(rows: Row[], branches: { id: string; name: string }[]): Promise<Row[]> {
  const needs = (id: string, name: string) => rows.some((row) => row[id] && !row[name]);
  const none = new Map<string, Named>();
  const [warehouses, items, accounts] = await Promise.all([
    needs("warehouseId", "warehouseCode") || needs("sourceWarehouseId", "fromWarehouseCode") || needs("sourceWarehouseId", "fromWarehouseName") || needs("destWarehouseId", "toWarehouseName") ? lookup("warehouses") : none,
    needs("itemId", "sku") ? lookup("items") : none,
    needs("accountId", "accountCode") ? lookup("accounts") : none,
  ]);
  const branchNames = new Map(branches.map((branch) => [branch.id, branch.name]));

  return rows.map((row) => {
    const text = (key: string) => typeof row[key] === "string" ? row[key] as string : undefined;
    const item = items.get(text("itemId") ?? "");
    const account = accounts.get(text("accountId") ?? "");
    const extra: Record<string, unknown> = {
      itemSku: text("sku") ?? item?.sku,
      itemName: item?.name,
      branchName: branchNames.get(text("branchId") ?? ""),
      warehouseCode: warehouses.get(text("warehouseId") ?? "")?.code,
      warehouseName: warehouses.get(text("warehouseId") ?? "")?.name,
      fromWarehouseCode: warehouses.get(text("sourceWarehouseId") ?? "")?.code,
      toWarehouseCode: warehouses.get(text("destWarehouseId") ?? "")?.code,
      fromWarehouseName: warehouses.get(text("sourceWarehouseId") ?? "")?.name,
      toWarehouseName: warehouses.get(text("destWarehouseId") ?? "")?.name,
      accountCode: account?.code,
      accountName: account?.name,
      docNumber: text("docNumber") ?? sourceTypes[text("sourceType") ?? text("targetType") ?? ""],
      journalNumber: text("number"),
      runningBalance: row.balance,
    };
    const filled = { ...row };
    for (const [key, value] of Object.entries(extra)) if (value !== undefined && !filled[key]) filled[key] = value;
    return filled;
  });
}
