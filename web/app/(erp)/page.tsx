"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { PageHeader } from "@/components/page-header";
import { api } from "@/lib/api";
import { formatDecimal, isZeroDecimal } from "@/lib/decimal";

// Kunci mengikuti respons GET /dashboard/queues (camelCase). Kunci tak dikenal tidak ditampilkan.
const queueTiles = [
  { key: "pendingApprovals", label: "Menunggu persetujuan", href: "/purchasing/approvals" },
  { key: "openSalesOrders", label: "Pesanan penjualan terbuka", href: "/sales/orders" },
  { key: "deliveriesToday", label: "Pengiriman hari ini", href: "/sales/deliveries" },
  { key: "unpaidInvoices", label: "Faktur belum lunas", href: "/sales/invoices" },
  { key: "overdueInvoices", label: "Faktur lewat jatuh tempo", href: "/sales/ar-aging" },
  { key: "heldBatches", label: "Batch ditahan", href: "/inventory/batches-serials?qualityStatus=ditahan" },
  { key: "lowStockItems", label: "Barang di bawah stok minimum", href: "/inventory/min-stock" },
  { key: "pendingSalesReturns", label: "Retur penjualan belum diposting", href: "/sales/returns" },
];

export default function Home() {
  const [queues, setQueues] = useState<Record<string, unknown>>();

  useEffect(() => {
    api<{ data: Record<string, unknown> | null }>("/dashboard/queues")
      .then(({ data }) => setQueues(data ?? {}))
      .catch(() => setQueues({}));
  }, []);

  const tiles = queueTiles.filter((tile) => typeof queues?.[tile.key] === "number");
  const overdue = typeof queues?.overdueAmount === "string" && !isZeroDecimal(queues.overdueAmount) ? queues.overdueAmount : "";

  return (
    <>
      <PageHeader title="Beranda" />
      <div className="workspace-home">
        <section className="report-links">
          <h2>Antrean kerja</h2>
          {queues && !tiles.length && <p className="muted">Tidak ada antrean untuk peran Anda.</p>}
        </section>
        <div className="stats">
          {tiles.map((tile) => (
            <Link key={tile.key} className="stat" href={tile.href}>
              <span className="muted">{tile.label}{tile.key === "overdueInvoices" && overdue && ` · Rp ${formatDecimal(overdue)}`}</span>
              <strong>{String(queues?.[tile.key])}</strong>
            </Link>
          ))}
        </div>
      </div>
    </>
  );
}
