"use client";

import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { EmptyState, Status } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";

const tableNames: Record<string, string> = {
  item: "Barang", party: "Kontak", journal_entry: "Jurnal", stock_ledger: "Mutasi stok",
  purchase_order: "Pesanan pembelian", vendor_bill: "Tagihan pemasok", sales_order: "Pesanan penjualan",
  sales_invoice: "Faktur penjualan", approval_request: "Permintaan persetujuan", app_notification: "Notifikasi",
  doc_assignment: "Penugasan", doc_comment: "Komentar",
};

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function StagingStatusScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [data, setData] = useState<Record<string, unknown> | null>(null);
  const [problem, setProblem] = useState("");

  useEffect(() => {
    api<{ data: Record<string, unknown> }>("/system/staging-status")
      .then((r) => { setData(r.data ?? r); setProblem(""); })
      .catch((e: unknown) => { setData(null); setProblem(e instanceof ApiError ? e.message : "Gagal memuat status lingkungan uji."); });
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const checklist = Array.isArray(data?.checklist) ? (data.checklist as { id: string; label: string; done: boolean }[]) : [];
  const guidance = Array.isArray(data?.rebuildGuidance) ? (data.rebuildGuidance as string[]) : [];
  const summary = data?.rowCounts && typeof data.rowCounts === "object"
    ? Object.entries(data.rowCounts as Record<string, number>).map(([table, count]) => [tableNames[table] ?? table, count] as const)
    : [];

  return <>
    <PageHeader title={screen.title} />
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!data ? <EmptyState icon={CircleAlert} title="Memuat status lingkungan…" /> : (
      <div style={{ display: "grid", gap: 20, maxWidth: 820 }}>
        <section style={{ padding: 16, border: "1px solid var(--border)", borderRadius: 8 }}>
          <h2 style={{ marginBottom: 8 }}>Status lingkungan</h2>
          <p>Lingkungan: <strong>{({ development: "Pengembangan", staging: "Uji", production: "Operasional", test: "Uji" } as Record<string, string>)[String(data.env)] ?? "Tidak diketahui"}</strong> <Status tone={data.isStaging ? "warn" : "good"}>{data.isStaging ? "Mode uji aktif" : "Mode biasa"}</Status></p>
          <p className="muted" style={{ marginTop: 4 }}>Cadangan terbaru tercatat: <strong>{String(data.backupCount ?? 0)}</strong></p>
        </section>

        {summary.length > 0 && (
          <section style={{ padding: 16, border: "1px solid var(--border)", borderRadius: 8 }}>
            <h2 style={{ marginBottom: 8 }}>Ringkasan jumlah transaksi</h2>
            <ul style={{ marginLeft: 18 }}>
              {summary.map(([k, v]) => <li key={k}>{k}: <strong>{String(v)}</strong></li>)}
            </ul>
          </section>
        )}

        {checklist.length > 0 && (
          <section style={{ padding: 16, border: "1px solid var(--border)", borderRadius: 8 }}>
            <h2 style={{ marginBottom: 8 }}>Daftar periksa uji sebelum pembaruan</h2>
            <ul style={{ marginLeft: 18 }}>
              {checklist.map((item) => <li key={item.id}>{item.label.replace(/\binvariant ledger\b/gi, "konsistensi buku besar").replace(/\b(lingkungan )?staging\b/gi, "lingkungan uji")} <Status tone={item.done ? "good" : "warn"}>{item.done ? "Selesai" : "Belum"}</Status></li>)}
            </ul>
          </section>
        )}

        <section style={{ padding: 16, border: "1px solid var(--border)", borderRadius: 8 }}>
          <h2 style={{ marginBottom: 8 }}>Panduan pembersihan data uji</h2>
          <ul style={{ marginLeft: 18 }}>
            {guidance.map((line) => <li key={line} className="muted">{line.replace(/\bdraft\b/gi, "draf").replace(/\binvariant ledger\b/gi, "konsistensi buku besar").replace(/\b(lingkungan )?staging\b/gi, "lingkungan uji")}</li>)}
          </ul>
        </section>
      </div>
    )}
  </>;
}
