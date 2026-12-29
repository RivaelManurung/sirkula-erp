"use client";

import { showDate } from "@/lib/business-date";
import { useState } from "react";
import { CalendarCheck, CircleAlert, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { ActivityForm } from "./activity-form";
import { activityTypeLabels, localToday, post, useList, type Activity, type Named } from "./shared";

export function ActivitiesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const today = localToday();
  const [due, setDue] = useState("");
  const [revision, setRevision] = useState(0);
  const [form, setForm] = useState<{ row?: Activity } | null>(null);
  const [error, setError] = useState("");
  const { rows, problem } = useList<Activity>(`/crm/activities${due ? `?due=${due}&today=${today}` : ""}`, revision);
  const { rows: reminders = [] } = useList<Activity>(`/crm/activities?due=reminder&today=${today}`, revision);
  const { rows: branches = [] } = useList<Named>("/branches");
  const { rows: owners = [] } = useList<Named>("/crm/owners");

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, "sales_orders:create");
  const reload = () => { setForm(null); setError(""); setRevision((x) => x + 1); };

  return <>
    <PageHeader title={screen.title}>
      {canEdit && <button type="button" className="button primary" onClick={() => setForm({})}><Plus size={15} /> Catat aktivitas</button>}
    </PageHeader>
    <div className="filters">
      <Select aria-label="Tampilkan" value={due} onChange={(e) => setDue(e.target.value)}>
        <option value="">Semua aktivitas</option>
        <option value="reminder">Perlu diingatkan</option>
        <option value="overdue">Lewat tenggat</option>
      </Select>
    </div>
    {reminders.length > 0 && <p className="notice" role="status">{reminders.length} aktivitas perlu ditindaklanjuti hari ini.</p>}
    {(problem || error) && <div className="form-message" role="alert"><p>{error || problem}</p></div>}

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat aktivitas…" />
      : rows.length === 0 ? <EmptyState icon={CalendarCheck} title="Belum ada aktivitas" description="Catat telepon, kunjungan, atau tugas." />
      : <DataTable listTools rows={rows} title="Daftar aktivitas" columns={[
        { key: "dueDate", label: "Tenggat", render: (r) => showDate(r.dueDate) },
        { key: "type", label: "Jenis", render: (r) => activityTypeLabels[r.type] ?? r.type },
        { key: "subject", label: "Judul", render: (r) => r.subject },
        { key: "relatedName", label: "Terkait", render: (r) => r.relatedName || "—" },
        { key: "ownerName", label: "Penanggung jawab", render: (r) => r.ownerName },
        { key: "done", label: "Status", render: (r) => r.done ? <Status tone="good">Selesai</Status>
          : r.dueDate && r.dueDate < today ? <Status tone="bad">Lewat tenggat</Status> : <Status>Terbuka</Status> },
        { key: "actions", label: "Aksi", render: (r) => canEdit && <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
          <button type="button" className="button" onClick={() => setForm({ row: r })}>Ubah</button>
          {!r.done && <button type="button" className="button" onClick={async () => {
            try {
              await post(`/crm/activities/${encodeURIComponent(r.id)}`, { ...r, done: true }, "PUT");
              reload();
            } catch (failure) { setError((failure as Error).message); }
          }}>Selesai</button>}
        </div> },
      ]} />}

    {form && <ActivityForm activity={form.row} branches={branches} owners={owners} onClose={() => setForm(null)} onSaved={reload} />}
  </>;
}
