"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { useSession } from "@/components/session";
import type { Row } from "@/components/resource-list";
import { api, has } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { formatDecimal, formatQty } from "@/lib/decimal";

type Stock = { warehouseId: string; warehouseName: string; qty: string; reservedQty: string; availableQty: string; uomCode: string };
type Order = {
  docNumber?: string; customerName?: string; branchName?: string; docDate: string; deliveryDate?: string; salespersonName?: string;
  lines?: { id: string; uomCode?: string; qty: string; unitPrice: string; lineTotal: string }[];
};
type Other = { id: string; orderDocNumber?: string; salesOrderId?: string; warehouseName: string; remainingQty: string; createdAt: string };

/** Sumber yang gagal dimuat (mis. tanpa hak akses) disembunyikan, bukan menggagalkan halaman. */
function useData<T>(path: string | undefined) {
  const [result, setResult] = useState<{ path: string; data: T | null }>();
  useEffect(() => {
    if (!path) return;
    const controller = new AbortController();
    api<{ data: T }>(path, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setResult({ path, data }); })
      .catch(() => { if (!controller.signal.aborted) setResult({ path, data: null }); });
    return () => controller.abort();
  }, [path]);
  return result && result.path === path ? result.data : undefined;
}

export function ReservationDetail({ row }: { row: Row }) {
  const user = useSession();
  const itemId = String(row.itemId);
  const orderId = row.salesOrderId ? String(row.salesOrderId) : "";
  const orderHref = (id: string) => `/sales/orders/${encodeURIComponent(id)}`;

  const stock = useData<Stock[]>(has(user, "inventory:view") ? `/inventory/balances?itemId=${encodeURIComponent(itemId)}` : undefined);
  const order = useData<Order>(orderId && has(user, "sales_orders:view") ? `/sales-orders/${encodeURIComponent(orderId)}` : undefined);
  const others = useData<Other[]>(`/stock-reservations?status=aktif&itemId=${encodeURIComponent(itemId)}`);

  const line = order?.lines?.find((entry) => entry.id === row.salesOrderLineId);
  const rest = others?.filter((entry) => entry.id !== row.id) ?? [];
  const additions = [
    { label: "Pesanan pembelian", href: "/purchasing/orders/new", allowed: has(user, "purchase_orders:create") },
    { label: "Transfer stok", href: "/inventory/transfers", allowed: has(user, "inventory:create") },
    { label: "Penyesuaian stok", href: "/inventory/adjustments", allowed: has(user, "inventory:create") },
    { label: "Barang baru", href: "/inventory/items/new", allowed: has(user, "items:create") },
  ].filter((entry) => entry.allowed);

  return <>
    {has(user, "inventory:view") && <section className="page-section">
      <h2>Posisi stok per gudang</h2>
      {stock?.length ? <div className="table-wrap"><table className="mini-table">
        <thead><tr><th>Gudang</th><th className="num">Stok fisik</th><th className="num">Direservasi</th><th className="num">Tersedia</th><th>Satuan</th></tr></thead>
        <tbody>{stock.map((entry) => <tr key={entry.warehouseId} className={entry.warehouseId === row.warehouseId ? "current-row" : undefined}>
          <td>{entry.warehouseName}{entry.warehouseId === row.warehouseId && <span className="muted"> · gudang reservasi ini</span>}</td>
          <td className="num">{formatQty(entry.qty)}</td><td className="num">{formatQty(entry.reservedQty || "0")}</td>
          <td className="num">{formatQty(entry.availableQty || "0")}</td><td>{entry.uomCode}</td>
        </tr>)}</tbody>
      </table></div> : <p className="muted">{stock === undefined ? "Memuat stok…" : stock ? "Belum ada stok untuk barang ini." : "Saldo stok tidak dapat dimuat."}</p>}
      <p className="product-actions"><Link className="button" href={`/inventory/stock-card?itemId=${encodeURIComponent(itemId)}`}>Kartu stok</Link></p>
    </section>}

    {orderId && has(user, "sales_orders:view") && <section className="page-section">
      <h2>Pesanan asal</h2>
      {order ? <>
        <dl className="detail-rows">
          <div><dt>Nomor pesanan</dt><dd><Link href={orderHref(orderId)}>{order.docNumber ?? "Draf pesanan"}</Link></dd></div>
          <div><dt>Pelanggan</dt><dd>{order.customerName}</dd></div>
          <div><dt>Tanggal pesanan</dt><dd>{showDate(order.docDate)}</dd></div>
          {order.deliveryDate && <div><dt>Rencana kirim</dt><dd>{showDate(order.deliveryDate)}</dd></div>}
          {order.salespersonName && <div><dt>Tenaga penjual</dt><dd>{order.salespersonName}</dd></div>}
          {line && <>
            <div><dt>Jumlah dipesan</dt><dd>{formatQty(line.qty)} {line.uomCode}</dd></div>
            <div><dt>Harga satuan</dt><dd>Rp {formatDecimal(line.unitPrice)}</dd></div>
            <div><dt>Nilai baris termasuk pajak</dt><dd>Rp {formatDecimal(line.lineTotal)}</dd></div>
          </>}
        </dl>
        <p className="muted">Pelepasan reservasi dilakukan dari halaman pesanan.</p>
      </> : <p className="muted">{order === undefined ? "Memuat pesanan…" : "Pesanan tidak dapat dimuat."}</p>}
    </section>}

    <section className="page-section">
      <h2>Reservasi aktif lain untuk barang ini</h2>
      {rest.length ? <div className="table-wrap"><table className="mini-table">
        <thead><tr><th>Pesanan</th><th>Gudang</th><th className="num">Sisa aktif</th><th>Dibuat</th></tr></thead>
        <tbody>{rest.map((entry) => <tr key={entry.id}>
          <td>{entry.salesOrderId ? <Link href={orderHref(entry.salesOrderId)}>{entry.orderDocNumber ?? "Draf pesanan"}</Link> : "—"}</td>
          <td>{entry.warehouseName}</td><td className="num">{formatQty(entry.remainingQty)}</td><td>{showDate(entry.createdAt, true)}</td>
        </tr>)}</tbody>
      </table></div> : <p className="muted">{others === undefined ? "Memuat reservasi…" : "Tidak ada reservasi aktif lain."}</p>}
    </section>

    <section className="page-section">
      <h2>Tambah stok atau barang</h2>
      {additions.length > 0 && <p className="product-actions">{additions.map((entry) => <Link key={entry.href} className="button" href={entry.href}>{entry.label}</Link>)}</p>}
      {!has(user, ["purchase_orders:create", "inventory:create"]) && <p className="muted">Akun ini tidak memiliki izin menambah stok. Penambahan stok dilakukan oleh bagian pembelian atau gudang.</p>}
    </section>
  </>;
}
