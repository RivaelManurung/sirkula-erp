"use client";

import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";

type Rec = Record<string, unknown> & { id: string };

const txt = (r: Rec, k: string, fallback = "—") => {
  const v = r[k];
  return v == null || v === "" ? fallback : String(v);
};

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function ClosingScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [periods, setPeriods] = useState<Rec[]>();
  const [years, setYears] = useState<Rec[]>();
  const [periodChecklist, setPeriodChecklist] = useState<Record<string, unknown> | null>(null);
  const [yearChecklist, setYearChecklist] = useState<Record<string, unknown> | null>(null);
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
      const r = await api<{ data: Record<string, unknown> }>(`/closing/period-checklist?periodId=${encodeURIComponent(id)}`);
      setPeriodChecklist({ periodId: id, ...r.data });
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memeriksa checklist periode.");
    }
  }

  async function closePeriod(id: string) {
    setProblem(""); setNotice("");
    try {
      await api(`/closing/periods/${encodeURIComponent(id)}/close`, { method: "POST", body: JSON.stringify({ force: false }) });
      setNotice("Periode berhasil ditutup dan dikunci.");
      setPeriodChecklist(null);
      setRevision((v) => v + 1);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menutup periode.");
    }
  }

  async function checkYear(id: string) {
    setProblem(""); setNotice("");
    try {
      const r = await api<{ data: Record<string, unknown> }>(`/closing/year-checklist?fiscalYearId=${encodeURIComponent(id)}`);
      setYearChecklist({ fiscalYearId: id, ...r.data });
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memeriksa checklist tahun buku.");
    }
  }

  async function closeYear(id: string) {
    setProblem(""); setNotice("");
    try {
      await api(`/closing/years/${encodeURIComponent(id)}/close`, { method: "POST", body: JSON.stringify({}) });
      setNotice("Tahun buku berhasil ditutup beserta jurnal penutup per cabang.");
      setYearChecklist(null);
      setRevision((v) => v + 1);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menutup tahun buku.");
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
            { key: "startDate", label: "Mulai", render: (r) => txt(r, "startDate") },
            { key: "endDate", label: "Sampai", render: (r) => txt(r, "endDate") },
            { key: "status", label: "Status", render: (r) => <Status tone={r.status === "locked" ? "good" : "warn"}>{r.status === "locked" ? "Terkunci" : "Terbuka"}</Status> },
            { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
              <button type="button" className="button" onClick={() => void checkPeriod(r.id)}>Checklist</button>
              {r.status !== "locked" && canPost && <button type="button" className="button primary" onClick={() => void closePeriod(r.id)}>Tutup &amp; kunci</button>}
            </span> },
          ]} />}

      {periodChecklist && (
        <div style={{ marginTop: 12, padding: 12, border: "1px solid var(--border)", borderRadius: 8 }}>
          <strong>Hasil checklist periode</strong>
          <ul style={{ margin: "8px 0 0 18px" }}>
            {Array.isArray(periodChecklist.checks) ? (periodChecklist.checks as { label?: string; name?: string; ok?: boolean; detail?: string }[]).map((c, i) => (
              <li key={i}><Status tone={c.ok ? "good" : "bad"}>{c.ok ? "Lulus" : "Periksa"}</Status> {c.label ?? c.name} {c.detail ? `— ${c.detail}` : ""}</li>
            )) : <li><pre style={{ fontSize: 12 }}>{JSON.stringify(periodChecklist, null, 2)}</pre></li>}
          </ul>
        </div>
      )}
    </section>

    <section style={{ borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <h2>Tutup tahun buku</h2>
      {!years ? <EmptyState icon={CircleAlert} title="Memuat tahun buku…" />
        : years.length === 0 ? <p className="muted">Belum ada tahun buku.</p>
          : <DataTable rows={years} title="Tahun buku" columns={[
            { key: "code", label: "Kode", render: (r) => txt(r, "code") },
            { key: "name", label: "Nama", render: (r) => txt(r, "name") },
            { key: "startDate", label: "Mulai", render: (r) => txt(r, "startDate") },
            { key: "endDate", label: "Sampai", render: (r) => txt(r, "endDate") },
            { key: "status", label: "Status", render: (r) => <Status tone={r.status === "closed" ? "good" : "warn"}>{r.status === "closed" ? "Ditutup" : "Terbuka"}</Status> },
            { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
              <button type="button" className="button" onClick={() => void checkYear(r.id)}>Checklist</button>
              {r.status !== "closed" && canPost && <button type="button" className="button primary" onClick={() => void closeYear(r.id)}>Tutup tahun</button>}
              {r.status === "closed" && canCancel && <button type="button" className="button" onClick={() => setReopenYear(r)}>Buka kembali</button>}
            </span> },
          ]} />}

      {yearChecklist && (
        <div style={{ marginTop: 12, padding: 12, border: "1px solid var(--border)", borderRadius: 8 }}>
          <strong>Hasil checklist tahun buku</strong>
          <ul style={{ margin: "8px 0 0 18px" }}>
            {Array.isArray(yearChecklist.checks) ? (yearChecklist.checks as { label?: string; name?: string; ok?: boolean; detail?: string }[]).map((c, i) => (
              <li key={i}><Status tone={c.ok ? "good" : "bad"}>{c.ok ? "Lulus" : "Periksa"}</Status> {c.label ?? c.name} {c.detail ? `— ${c.detail}` : ""}</li>
            )) : <li><pre style={{ fontSize: 12 }}>{JSON.stringify(yearChecklist, null, 2)}</pre></li>}
          </ul>
        </div>
      )}
    </section>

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
