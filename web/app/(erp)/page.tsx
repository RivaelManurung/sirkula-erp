"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { PageHeader } from "@/components/page-header";
import { api } from "@/lib/api";

type QueueItem = { key?: string; label?: string; count?: number; href?: string };

const queueLinks: Record<string, string> = {
  pending_approvals: "/pembelian/persetujuan",
  approvals: "/pembelian/persetujuan",
  pending_deliveries: "/sales/deliveries?status=draft",
  deliveries: "/sales/deliveries",
  open_orders: "/sales/orders?status=posted",
  overdue_invoices: "/sales/invoices?status=posted",
  sales_invoices: "/sales/invoices",
};

export default function Home() {
  const [queues, setQueues] = useState<QueueItem[]>();

  useEffect(() => {
    api<{ data: QueueItem[] | Record<string, number> | null }>("/dashboard/queues")
      .then(({ data }) => setQueues(Array.isArray(data) ? data : Object.entries(data ?? {})
        .filter(([, count]) => typeof count === "number")
        .map(([key, count]) => ({ key, label: key.replaceAll("_", " "), count }))))
      .catch(() => setQueues([]));
  }, []);

  return (
    <>
      <PageHeader title="Beranda" />
      <div className="workspace-home">
        <section className="report-links">
          <h2>Antrean kerja</h2>
          {queues && !queues.length && <p className="muted">Tidak ada antrean untuk peran Anda.</p>}
        </section>
        <div className="stats">
          {queues?.map((queue, index) => (
            <Link key={queue.key ?? index} className="stat" href={queue.href || queueLinks[queue.key ?? ""] || "/"}>
              <span className="muted">{queue.label || queue.key}</span>
              <strong>{queue.count ?? 0}</strong>
            </Link>
          ))}
        </div>
      </div>
    </>
  );
}
