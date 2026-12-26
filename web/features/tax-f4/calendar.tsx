"use client";

import { useEffect, useState } from "react";
import { CircleAlert, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";

type Rec = Record<string, unknown> & { id: string };
const txt = (r: Rec, k: string, fallback = "—") => (r[k] == null || r[k] === "" ? fallback : String(r[k]));

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function TaxCalendarScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [year, setYear] = useState(() => String(new Date().getFullYear()));
  const [events, setEvents] = useState<Rec[]>();
  const [holidays, setHolidays] = useState<Rec[]>([]);
  const [addHoliday, setAddHoliday] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Rec[] }>(`/tax/calendar?year=${encodeURIComponent(year)}`)
      .then((r) => { setEvents((r.data ?? []).map((x, i) => ({ ...x, id: String(x.id ?? `${x.dueDate}-${i}`) }))); setProblem(""); })
      .catch((e: unknown) => { setEvents([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat kalender pajak."); });
    api<{ data: Rec[] }>("/tax/holidays")
      .then((r) => setHolidays((r.data ?? []).map((x) => ({ ...x, id: String(x.id) }))))
      .catch(() => setHolidays([]));
  }, [year, revision]);

  async function deleteHoliday(id: string) {
    setProblem(""); setNotice("");
    try {
      await api(`/tax/holidays/${encodeURIComponent(id)}`, { method: "DELETE" });
      setNotice("Hari libur dihapus.");
      setRevision((v) => v + 1);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menghapus hari libur.");
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, ["tax:create", "admin_settings:create"]);

  return <>
    <PageHeader title={screen.title}>
      {canEdit && (
        <button type="button" className="button primary" onClick={() => setAddHoliday(true)}><Plus /> Tambah hari libur</button>
      )}
    </PageHeader>
    <p className="muted" style={{ marginBottom: 12 }}>
      <Status tone="warn">Belum diverifikasi (Lampiran A V-24)</Status> — verifikasi ulang jatuh tempo PMK 81/2024 terhadap ketentuan terbaru.
    </p>
    <div className="form-fields" style={{ maxWidth: 220, marginBottom: 16 }}>
      <label className="form-field"><span>Tahun</span><input type="number" min={2020} max={2035} value={year} onChange={(e) => setYear(e.target.value)} /></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    <section style={{ marginBottom: 24 }}>
      <h2>Jatuh tempo setor &amp; lapor</h2>
      {!events ? <EmptyState icon={CircleAlert} title="Memuat jadwal…" />
        : events.length === 0 ? <p className="muted">Tidak ada jadwal pajak untuk tahun ini.</p>
          : <DataTable rows={events} title="Kalender pajak" columns={[
            { key: "period", label: "Masa", render: (r) => txt(r, "period") },
            { key: "taxType", label: "Jenis pajak", render: (r) => txt(r, "taxType", txt(r, "label", txt(r, "name"))) },
            { key: "obligation", label: "Kewajiban", render: (r) => txt(r, "obligation", txt(r, "kind")) },
            { key: "dueDate", label: "Jatuh tempo", render: (r) => txt(r, "dueDate") },
            { key: "status", label: "Status", render: (r) => r.adjusted ? <Status tone="warn">Digeser hari kerja</Status> : <Status tone="good">Sesuai jadwal</Status> },
          ]} />}
    </section>

    <section style={{ borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <h2>Hari libur nasional</h2>
      {holidays.length === 0 ? <p className="muted">Belum ada hari libur terdaftar.</p>
        : <DataTable rows={holidays} title="Daftar hari libur" columns={[
          { key: "holidayDate", label: "Tanggal", render: (r) => txt(r, "holidayDate", txt(r, "date")) },
          { key: "name", label: "Keterangan", render: (r) => txt(r, "name") },
          { key: "id", label: "Aksi", render: (r) => canEdit ? (
            <button type="button" className="button icon-button" aria-label="Hapus hari libur" onClick={() => void deleteHoliday(r.id)}><Trash2 /></button>
          ) : "—" },
        ]} />}
    </section>

    {addHoliday && (
      <DocumentForm
        title="Tambah hari libur pajak"
        submitLabel="Simpan"
        fields={[
          { name: "holidayDate", label: "Tanggal", kind: "date", required: true },
          { name: "name", label: "Nama hari libur", required: true },
        ]}
        onClose={() => setAddHoliday(false)}
        onSave={async (v) => {
          await api("/tax/holidays", { method: "POST", body: JSON.stringify(v) });
          setAddHoliday(false);
          setNotice("Hari libur ditambahkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
