"use client";

import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { EmptyState, Status } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";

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
      .catch((e: unknown) => { setData(null); setProblem(e instanceof ApiError ? e.message : "Gagal memuat status staging."); });
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const checklist = Array.isArray(data?.checklist) ? (data.checklist as string[]) : [];
  const summary = data?.transactionCounts && typeof data.transactionCounts === "object"
    ? Object.entries(data.transactionCounts as Record<string, unknown>)
    : [];

  return <>
    <PageHeader title={screen.title} />
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!data ? <EmptyState icon={CircleAlert} title="Memuat status lingkungan…" /> : (
      <div style={{ display: "grid", gap: 20, maxWidth: 820 }}>
        <section style={{ padding: 16, border: "1px solid var(--border)", borderRadius: 8 }}>
          <h2 style={{ marginBottom: 8 }}>Status lingkungan</h2>
          <p>Lingkungan: <strong>{String(data.env ?? "unknown")}</strong> <Status tone={data.isStaging ? "warn" : "good"}>{data.isStaging ? "Staging" : "Operasional / Dev"}</Status></p>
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
            <h2 style={{ marginBottom: 8 }}>Checklist uji sebelum pembaruan</h2>
            <ul style={{ marginLeft: 18 }}>
              {checklist.map((item, idx) => <li key={idx}>{item}</li>)}
            </ul>
          </section>
        )}

        <section style={{ padding: 16, border: "1px solid var(--border)", borderRadius: 8 }}>
          <h2 style={{ marginBottom: 8 }}>Panduan pembersihan data uji</h2>
          <p className="muted">
            {String(data.resetGuide ?? "Data uji tidak dihapus lewat tombol hapus di aplikasi. Bangun ulang database bersih, jalankan migrasi dan seed, lalu muat ulang master data dari file impor yang sudah diverifikasi.")}
          </p>
        </section>
      </div>
    )}
  </>;
}
