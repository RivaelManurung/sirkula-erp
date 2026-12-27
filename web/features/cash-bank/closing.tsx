"use client";

import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { ClosingChecks, closingErrorDetails, type ClosingCheck } from "@/components/closing-checks";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";

type Rec = Record<string, unknown> & { id: string };

const txt = (r: Rec, k: string, fallback = "—") => {
  const v = r[k];
  return v == null || v === "" ? fallback : String(v);
};

type Checklist = { allPassed?: boolean; items?: ClosingCheck[]; checks?: ClosingCheck[] };

function ChecklistResult({ title, result }: { title: string; result: Checklist }) {
  const checks = result.checks ?? result.items ?? [];
  const passed = result.allPassed ?? (checks.length > 0 && checks.every((item) => item.passed));
  return <section className="document-section">
    <strong>{title}</strong> <Status tone={passed ? "good" : "bad"}>{passed ? "Siap ditutup" : "Belum siap"}</Status>
    <ClosingChecks checks={checks} />
  </section>;
}

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function ClosingScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [closing, setClosing] = useState<{ row: Rec; kind: "period" | "year" }>();
  const user = useSession();
  const [periods, setPeriods] = useState<Rec[]>();
  const [years, setYears] = useState<Rec[]>();
  const [periodChecklist, setPeriodChecklist] = useState<Checklist | null>(null);
  const [yearChecklist, setYearChecklist] = useState<Checklist | null>(null);
  const [reopenYear, setReopenYear] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Rec[] }>("/periods")
      .then((r) => setPeriods((r.data ?? []).map((x) => ({ ...x, id: String(x.id) }))))
      .catch(() => setPeriods([]));
    api<{ data: Rec[] }>("/fiscal-years")
      .then((r) => setYears((r.data ?? []).map((x) => ({ ...x, id: String(x.id) }))))
      .catch(() => setYears([]));
  }, [revision]);

  async function checkPeriod(id: string) {
    setProblem(""); setNotice("");
    try {
      const r = await api<{ data: Checklist }>(`/periods/${encodeURIComponent(id)}/checklist`).catch((error: unknown) => {
        if (!(error instanceof ApiError) || error.status !== 404) throw error;
        return api<{ data: Checklist }>(`/closing/period-checklist?periodId=${encodeURIComponent(id)}`);
      });
      setPeriodChecklist(r.data);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memeriksa checklist periode.");
    }
  }

  async function checkYear(id: string) {
    setProblem(""); setNotice("");
    try {
      const r = await api<{ data: Checklist }>(`/fiscal-years/${encodeURIComponent(id)}/checklist`).catch((error: unknown) => {
        if (!(error instanceof ApiError) || error.status !== 404) throw error;
        return api<{ data: Checklist }>(`/closing/year-checklist?fiscalYearId=${encodeURIComponent(id)}`);
      });
      setYearChecklist(r.data);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memeriksa checklist tahun buku.");
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canPost = has(user, "accounting:post");
  const canCancel = has(user, "accounting:cancel");

  return <>
    <PageHeader title={screen.title} />
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    <section style={{ marginBottom: 24 }}>
      <h2>Tutup periode bulanan</h2>
      {!periods ? <EmptyState icon={CircleAlert} title="Memuat periode…" />
        : periods.length === 0 ? <p className="muted">Belum ada periode akuntansi.</p>
          : <DataTable rows={periods} title="Periode akuntansi" columns={[
            { key: "code", label: "Kode", render: (r) => txt(r, "code") },
            { key: "name", label: "Nama periode", render: (r) => txt(r, "name") },
            { key: "startDate", label: "Mulai", render: (r) => showDate(txt(r, "startDate", "")) },
            { key: "endDate", label: "Sampai", render: (r) => showDate(txt(r, "endDate", "")) },
            { key: "status", label: "Status", render: (r) => <Status tone={r.status === "locked" ? "good" : "warn"}>{r.status === "locked" ? "Terkunci" : "Terbuka"}</Status> },
            { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
              <button type="button" className="button" onClick={() => void checkPeriod(r.id)}>Checklist</button>
              {r.status !== "locked" && canPost && <button type="button" className="button primary" onClick={() => setClosing({ row: r, kind: "period" })}>Tutup &amp; kunci</button>}
            </span> },
          ]} />}

      {periodChecklist && <ChecklistResult title="Hasil checklist periode" result={periodChecklist} />}
    </section>

    <section style={{ borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <h2>Tutup tahun buku</h2>
      {!years ? <EmptyState icon={CircleAlert} title="Memuat tahun buku…" />
        : years.length === 0 ? <p className="muted">Belum ada tahun buku.</p>
          : <DataTable rows={years} title="Tahun buku" columns={[
            { key: "code", label: "Kode", render: (r) => txt(r, "code") },
            { key: "name", label: "Nama", render: (r) => txt(r, "name") },
            { key: "startDate", label: "Mulai", render: (r) => showDate(txt(r, "startDate", "")) },
            { key: "endDate", label: "Sampai", render: (r) => showDate(txt(r, "endDate", "")) },
            { key: "status", label: "Status", render: (r) => <Status tone={r.status === "closed" ? "good" : "warn"}>{r.status === "closed" ? "Ditutup" : "Terbuka"}</Status> },
            { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
              <button type="button" className="button" onClick={() => void checkYear(r.id)}>Checklist</button>
              {r.status !== "closed" && canPost && <button type="button" className="button primary" onClick={() => setClosing({ row: r, kind: "year" })}>Tutup tahun</button>}
              {r.status === "closed" && canCancel && <button type="button" className="button" onClick={() => setReopenYear(r)}>Buka kembali</button>}
            </span> },
          ]} />}

      {yearChecklist && <ChecklistResult title="Hasil checklist tahun buku" result={yearChecklist} />}
    </section>

    {closing && <DocumentForm
      title={`Tutup ${closing.kind === "period" ? "periode" : "tahun buku"} ${txt(closing.row, "name", txt(closing.row, "code"))}`}
      description={closing.kind === "period"
        ? "Periode akan dikunci. Transaksi baru pada periode ini akan ditolak."
        : "Jurnal penutup akan dibuat untuk setiap cabang dan tahun buku akan ditutup."}
      submitLabel="Konfirmasi penutupan"
      renderErrorDetails={closingErrorDetails}
      fields={[{ name: "reason", label: "Alasan penutupan", kind: "textarea", required: true }]}
      onClose={() => setClosing(undefined)}
      onSave={async ({ reason }) => {
        const period = closing.kind === "period";
        await api(`/closing/${period ? "periods" : "years"}/${encodeURIComponent(closing.row.id)}/close`, {
          method: "POST", body: JSON.stringify({ reason, ...(period ? { force: false } : {}) }),
        });
        setNotice(period ? "Periode berhasil ditutup dan dikunci." : "Tahun buku dan jurnal penutup berhasil disimpan.");
        if (period) setPeriodChecklist(null);
        else setYearChecklist(null);
        setClosing(undefined);
        setRevision((value) => value + 1);
      }}
    />}
    {reopenYear && (
      <DocumentForm
        title="Buka kembali tahun buku"
        description="Aksi ini akan membalik jurnal penutup tahun buku."
        submitLabel="Buka kembali"
        fields={[{ name: "reason", label: "Alasan pembukaan kembali", kind: "textarea", required: true }]}
        onClose={() => setReopenYear(null)}
        onSave={async (v) => {
          await api(`/closing/years/${encodeURIComponent(reopenYear.id)}/reopen`, {
            method: "POST",
            body: JSON.stringify({ reason: v.reason }),
          });
          setReopenYear(null);
          setNotice("Tahun buku dibuka kembali.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
