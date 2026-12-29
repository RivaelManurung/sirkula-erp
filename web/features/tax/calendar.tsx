"use client";

import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { Select } from "@/components/select";
import { today } from "@/lib/business-date";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { Toast } from "@/components/toast";

const calendarLabels: Record<string, string> = { pph_deposit: "Setor PPh", pph_report: "Lapor SPT Masa PPh", ppn_report: "Setor dan lapor PPN" };
const strCode = (r: Rec) => String(r.code ?? r.label);
type Rec = Record<string, unknown> & { id: string };
const txt = (r: Rec, k: string, fallback = "—") => (r[k] == null || r[k] === "" ? fallback : String(r[k]));

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function TaxCalendarScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [year, setYear] = useState(() => today().slice(0, 4));
  const [events, setEvents] = useState<Rec[]>();
  const [holidays, setHolidays] = useState<Rec[]>([]);
  const [addHoliday, setAddHoliday] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: { dueDates?: Rec[] } }>(`/tax/calendar?year=${encodeURIComponent(year)}`)
      .then((r) => { setEvents((r.data?.dueDates ?? []).map((x, i) => ({ ...x, id: `${x.code}-${x.dueDate}-${i}` }))); setProblem(""); })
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
      <Status tone="warn">Belum diverifikasi</Status> — verifikasi ulang jatuh tempo PMK 81/2024 terhadap ketentuan terbaru.
    </p>
    <div className="report-filters inline-filters">
      <label className="form-field"><span>Tahun</span><Select value={year} onChange={(e) => setYear(e.target.value)}>{Array.from({ length: 16 }, (_, index) => 2020 + index).map((option) => <option key={option} value={option}>{option}</option>)}</Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    <section style={{ marginBottom: 24 }}>
      <h2>Jatuh tempo setor &amp; lapor</h2>
      {!events ? <EmptyState icon={CircleAlert} title="Memuat jadwal…" />
        : events.length === 0 ? <p className="muted">Tidak ada jadwal pajak untuk tahun ini.</p>
          : <DataTable rows={events} title="Kalender pajak" detailTitle={(r) => calendarLabels[strCode(r)] ?? txt(r, "label")} columns={[
            { key: "label", label: "Kewajiban", render: (r) => (calendarLabels[strCode(r)] ?? txt(r, "label")) },
            { key: "originalDueDate", label: "Jadwal asli", render: (r) => txt(r, "originalDueDate") },
            { key: "dueDate", label: "Jatuh tempo", render: (r) => txt(r, "dueDate") },
            { key: "status", label: "Status", render: (r) => r.adjusted ? <Status tone="warn">Digeser hari kerja</Status> : <Status tone="good">Sesuai jadwal</Status> },
          ]} />}
    </section>

    <section style={{ borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <h2>Hari libur nasional</h2>
      {holidays.length === 0 ? <p className="muted">Belum ada hari libur terdaftar.</p>
        : <DataTable rows={holidays} title="Daftar hari libur" columns={[
          { key: "holidayDate", label: "Tanggal", render: (r) => txt(r, "holidayDate") },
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
          { name: "date", label: "Tanggal", kind: "date", required: true },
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
