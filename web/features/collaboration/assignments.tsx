"use client";

import { Select } from "@/components/select";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { assignmentStatusLabels } from "@/lib/finance-labels";
import { documentKinds, documentOptions, type DocumentOption } from "@/lib/document-options";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { value: string; label: string };
const txt = (r: Rec, k: string, fallback = "—") => (r[k] == null || r[k] === "" ? fallback : String(r[k]));

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function AssignmentsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const canViewAll = has(user, "admin_settings:view");
  const [scope, setScope] = useState<"mine" | "all">("mine");
  const [statusFilter, setStatusFilter] = useState("");
  const [rows, setRows] = useState<Rec[]>();
  const [creating, setCreating] = useState(false);
  const [editTarget, setEditTarget] = useState<Rec | null>(null);
  const [users, setUsers] = useState<Option[]>([]);
  const [documents, setDocuments] = useState<DocumentOption[]>([]);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const available = documentKinds.filter((kind) => has(user, kind.permissions));
    void documentOptions(available.map((kind) => kind.entity)).then(setDocuments);
    if (!canViewAll) { setUsers([{ value: user.id, label: user.name }]); return; }
    api<{ data: { id: string; name: string; email: string }[] }>("/users").then((r) => {
      setUsers((r.data ?? []).map((u) => ({ value: u.id, label: u.name || u.email })));
    }).catch(() => undefined);
  }, [canViewAll, user]);

  useEffect(() => {
    const qs = new URLSearchParams({ scope });
    if (statusFilter) qs.set("status", statusFilter);
    api<{ data: Rec[] }>(`/assignments?${qs}`)
      .then((r) => { setRows((r.data ?? []).map((x) => ({ ...x, id: String(x.id) }))); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat daftar tugas."); });
  }, [scope, statusFilter, revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  return <>
    <PageHeader title={screen.title}>
      <button type="button" className="button primary" onClick={() => setCreating(true)}><Plus /> Tugaskan dokumen</button>
    </PageHeader>
    <div className="report-filters inline-filters">
      <label className="form-field"><span>Cakupan</span>
        <Select value={scope} onChange={(e) => setScope(e.target.value as "mine" | "all")}>
          <option value="mine">Tugas saya</option>
          {canViewAll && <option value="all">Semua tugas</option>}
        </Select></label>
      <label className="form-field"><span>Status</span>
        <Select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
          <option value="">Semua status</option>
          {Object.entries(assignmentStatusLabels).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
        </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat tugas…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Tidak ada tugas" description="Dokumen yang ditugaskan ke Anda akan muncul di sini." />
        : <DataTable rows={rows} title="Daftar penugasan dokumen" columns={[
          { key: "entity", label: "Dokumen", render: (r) => documents.find((d) => d.value === `${r.entity}:${r.entityId}`)?.label
            ?? documentKinds.find((kind) => kind.entity === r.entity)?.label ?? "Dokumen lain" },
          { key: "assigneeName", label: "Penerima", render: (r) => txt(r, "assigneeName") },
          { key: "dueDate", label: "Tenggat", render: (r) => txt(r, "dueDate") },
          { key: "notes", label: "Catatan", render: (r) => txt(r, "notes") },
          { key: "status", label: "Status", render: (r) => {
            const st = assignmentStatusLabels[String(r.status ?? "open")] ?? { label: String(r.status ?? "—") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => (
            <button type="button" className="button" onClick={() => setEditTarget(r)}>Perbarui</button>
          ) },
        ]} />}

    {creating && (
      <DocumentForm
        title="Tugaskan dokumen"
        submitLabel="Simpan"
        fields={[
          { name: "document", label: "Dokumen", kind: "select", options: documents, required: true },
          { name: "assigneeId", label: "Ditugaskan kepada", kind: "select", options: users, required: true },
          { name: "dueDate", label: "Tenggat", kind: "date" },
          { name: "notes", label: "Catatan", kind: "textarea" },
        ]}
        onClose={() => setCreating(false)}
        onSave={async (v) => {
          const { document, ...values } = v;
          const [entity, entityId] = String(document).split(":");
          const branchId = documents.find((d) => d.value === document)?.branchId || user.branches[0]?.id;
          await api("/assignments", { method: "POST", body: JSON.stringify({ ...values, entity, entityId, branchId }) });
          setCreating(false);
          setNotice("Tugas berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {editTarget && (
      <DocumentForm
        title="Perbarui penugasan"
        submitLabel="Simpan"
        fields={[
          { name: "status", label: "Status", kind: "select", value: String(editTarget.status ?? "open"), options: Object.entries(assignmentStatusLabels).map(([value, v]) => ({ value, label: v.label })) },
          { name: "dueDate", label: "Tenggat", kind: "date", value: String(editTarget.dueDate ?? "") },
          { name: "notes", label: "Catatan", kind: "textarea", value: String(editTarget.notes ?? "") },
        ]}
        onClose={() => setEditTarget(null)}
        onSave={async (v) => {
          await api(`/assignments/${encodeURIComponent(editTarget.id)}`, { method: "PUT", body: JSON.stringify(v) });
          setEditTarget(null);
          setNotice("Penugasan diperbarui.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
