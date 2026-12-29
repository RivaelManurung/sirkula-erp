"use client";

import { DataTable, type Column } from "@/components/table";
import { formatDecimal } from "@/lib/decimal";

type Row = Record<string, unknown>;
type Line = Row & { id: string };

const text = (row: Row | undefined, key: string) => String(row?.[key] ?? "") || "—";
const column = (key: string, label: string): Column<Line> => ({ key, label, render: (row) => text(row, key) });
const qty = (key: string, label: string): Column<Line> => ({
  key, label, numeric: true, render: (row) => formatDecimal(String(row[key] ?? "0")),
});

const sourceLabels: Record<string, string> = {
  goods_receipt: "Penerimaan barang",
  delivery_note: "Surat jalan",
  sales_invoice: "Faktur penjualan",
  sales_return: "Retur penjualan",
  stock_transfer: "Transfer stok",
  stock_adjustment: "Penyesuaian stok",
  stock_opname: "Stok opname",
  stock_disposal: "Pemusnahan stok",
  repack: "Rakit/pecah",
};

/** Hasil jejak batch/seri tanpa menampilkan ID database. */
export function BatchTraceResult({ result }: { result: Row }) {
  const head = (result.batch ?? result.serial) as Row | undefined;
  const serial = result.serial as Row | undefined;
  const supplier = result.supplier as Row | undefined;
  const receipt = result.originReceipt as Row | undefined;
  const summary: [string, string][] = [
    ["Barang", text(head, "itemName")],
    serial ? ["Nomor seri", text(serial, "serialNo")] : ["Batch", text(head, "batchNo")],
    ["Kedaluwarsa", text(result.batch as Row | undefined, "expiryDate")],
    ["Status mutu", text(head, "qualityStatus")],
    ["Pemasok", text(supplier, "name")],
    ["Penerimaan asal", text(receipt, "number")],
  ];
  const table = (title: string, source: unknown, columns: Column<Line>[]) => {
    const rows = Array.isArray(source) ? (source as Row[]) : [];
    if (!rows.length) return null;
    return <section style={{ marginTop: 20 }}>
      <h2 style={{ fontSize: 14 }}>{title}</h2>
      <DataTable title={title} rows={rows.map((row, index) => ({ ...row, id: String(index) }))} columns={columns} />
    </section>;
  };

  return <>
    <dl className="detail-grid" style={{ maxWidth: 640, fontSize: 13 }}>
      {summary.map(([label, value]) => [<dt key={label}>{label}</dt>, <dd key={`${label}-value`}>{value}</dd>])}
    </dl>
    {table("Pelanggan terdampak", result.affectedCustomers, [
      column("customerName", "Pelanggan"), column("docNumber", "Surat jalan"), column("docDate", "Tanggal"), qty("qty", "Jumlah"),
    ])}
    {table("Surat jalan", result.deliveryNotes, [
      column("docNumber", "Nomor"), column("customerName", "Pelanggan"), column("docDate", "Tanggal"), qty("qty", "Jumlah"),
    ])}
    {table("Retur penjualan", result.salesReturns, [
      column("docNumber", "Nomor"), column("customerName", "Pelanggan"), column("docDate", "Tanggal"), qty("qty", "Jumlah"),
    ])}
    {table("Saldo per gudang", result.balances, [column("warehouseName", "Gudang"), qty("qty", "Jumlah")])}
    {table("Riwayat pergerakan", result.movements, [
      column("postingDate", "Tanggal"),
      { key: "sourceType", label: "Sumber", render: (row) => sourceLabels[String(row.sourceType ?? "").toLowerCase()] ?? "Lainnya" },
      column("warehouseName", "Gudang"),
      qty("qtyDelta", "Jumlah"),
    ])}
  </>;
}
