"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { home, modules } from "@/lib/navigation";

type QueueItem = {
  key?: string;
  label?: string;
  count?: number;
  href?: string;
};

const fallbackHref: Record<string, string> = {
  pending_approvals: "/pembelian/persetujuan",
  approvals: "/pembelian/persetujuan",
  pending_deliveries: "/sales/deliveries?status=draft",
  deliveries: "/sales/deliveries",
  open_orders: "/sales/orders?status=posted",
  overdue_invoices: "/sales/invoices?status=posted",
  sales_invoices: "/sales/invoices",
  open_quotations: "/sales/quotations?status=posted",
};

export default function Home() {
  const user = useSession();
  const [queues, setQueues] = useState<QueueItem[]>([]);
  const groups = modules
    .map((module) => ({
      title: module.title,
      screens: module.screens.filter((screen) => screen !== home && (!screen.permissions || has(user, screen.permissions))),
    }))
    .filter((group) => group.screens.length);

  useEffect(() => {
    api<{ data: QueueItem[] | Record<string, number> }>("/dashboard/queues")
      .then((res) => {
        if (Array.isArray(res.data)) {
          setQueues(res.data);
        } else if (res.data && typeof res.data === "object") {
          setQueues(
            Object.entries(res.data)
              .filter(([, v]) => typeof v === "number")
              .map(([key, count]) => ({
                key,
                label: key.replaceAll("_", " "),
                count,
                href: fallbackHref[key] ?? "/",
              })),
          );
        }
      })
      .catch(() => setQueues([]));
  }, []);

  return (
    <>
      <PageHeader title="Beranda" />
      <div className="home-content">
        {queues.length > 0 && (
          <section className="home-group" style={{ gridColumn: "1 / -1" }}>
            <h2>Antrean kerja</h2>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(180px, 1fr))", gap: 12 }}>
              {queues.map((q, idx) => {
                const href = q.href || (q.key ? fallbackHref[q.key] : undefined) || "/";
                return (
                  <Link
                    key={q.key ?? idx}
                    href={href}
                    className="home-link"
                    style={{ flexDirection: "column", alignItems: "flex-start", gap: 4, padding: 12 }}
                  >
                    <span style={{ fontSize: 12, color: "var(--muted)" }}>{q.label || q.key}</span>
                    <strong className="numeric" style={{ fontSize: 20 }}>
                      {q.count ?? 0}
                    </strong>
                  </Link>
                );
              })}
            </div>
          </section>
        )}
        {groups.map((group) => (
          <section key={group.title} className="home-group">
            <h2>{group.title}</h2>
            {group.screens.map(({ path, title, icon: Icon }) => (
              <Link key={path} href={path} className="home-link">
                <Icon />
                {title}
              </Link>
            ))}
          </section>
        ))}
      </div>
    </>
  );
}
