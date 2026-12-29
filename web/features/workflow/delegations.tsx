"use client";

import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, UserCheck } from "lucide-react";
import { DocumentForm, type Field } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDate } from "./labels";
import { Toast } from "@/components/toast";

type Delegation = {
  id: string; delegatorId: string; delegatorName: string; delegateId: string; delegateName: string;
  startDate: string; endDate: string; reason: string; active: boolean; state: string; canEdit: boolean;
};

const states: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  berlaku: { label: "Berlaku", tone: "good" },
  akan_datang: { label: "Akan datang", tone: "warn" },
  berakhir: { label: "Berakhir" },
  nonaktif: { label: "Nonaktif", tone: "bad" },
};

export function ApprovalDelegationsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Delegation[]>();
  const [users, setUsers] = useState<{ value: string; label: string }[]>([]);
  const [editing, setEditing] = useState<Delegation | "new">();
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/approval-delegations/user-options")
      .then((r) => setUsers(r.data.map((u) => ({ value: u.id, label: u.name }))))
      .catch(() => undefined);
  }, []);
  useEffect(() => {
    api<{ data: Delegation[] }>("/approval-delegations")
      .then((r) => { setRows(r.data); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat delegasi."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const isAdmin = has(user, "admin_settings:create");
  const current = editing === "new" || !editing ? undefined : editing;
  const delegatorField: Field[] = !current && isAdmin
    ? [{ name: "delegatorId", label: "Pemberi wewenang", kind: "select", required: true, options: users, value: user.id }]
    : [];

  return <>
    <PageHeader title={screen.title}>
      <button type="button" className="button primary" onClick={() => setEditing("new")}><Plus size={15} /> Tambah Delegasi</button>
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat delegasi…" />
      : rows.length === 0 ? <EmptyState icon={UserCheck} title="Belum ada delegasi" description="Tunjuk pengganti yang memutuskan persetujuan selama Anda berhalangan." />
        : <DataTable rows={rows} title="Daftar delegasi" columns={[
          { key: "delegatorName", label: "Pemberi", render: (r) => r.delegatorName },
          { key: "delegateName", label: "Pengganti", render: (r) => r.delegateName },
          { key: "startDate", label: "Mulai", render: (r) => formatDate(r.startDate) },
          { key: "endDate", label: "Selesai", render: (r) => formatDate(r.endDate) },
          { key: "reason", label: "Alasan", render: (r) => r.reason || "—" },
          { key: "state", label: "Status", render: (r) => <Status tone={states[r.state]?.tone}>{states[r.state]?.label ?? r.state}</Status> },
          { key: "canEdit", label: "Aksi", render: (r) => r.canEdit ? <button type="button" className="button" onClick={() => setEditing(r)}>Ubah</button> : "—" },
        ]} />}
    {editing && <DocumentForm
      title={current ? "Ubah Delegasi" : "Tambah Delegasi"}
      description="Pengganti hanya dapat memutuskan sebatas peran dan cabang pemberi, tidak untuk pengajuannya sendiri."
      fields={[
        ...delegatorField,
        { name: "delegateId", label: "Pengganti", kind: "select", required: true, options: users.filter((u) => current ? u.value !== current.delegatorId : isAdmin || u.value !== user.id), value: current?.delegateId },
        { name: "startDate", label: "Tanggal mulai", kind: "date", required: true, value: current?.startDate },
        { name: "endDate", label: "Tanggal selesai", kind: "date", required: true, value: current?.endDate },
        { name: "reason", label: "Alasan", kind: "textarea", value: current?.reason },
        ...(current ? [{ name: "active", label: "Aktif", kind: "check" as const, value: current.active }] : []),
      ]}
      onClose={() => setEditing(undefined)}
      onSave={async (values) => {
        await api(current ? `/approval-delegations/${encodeURIComponent(current.id)}` : "/approval-delegations",
          { method: current ? "PUT" : "POST", body: JSON.stringify(values) });
        setEditing(undefined);
        setNotice("Delegasi tersimpan.");
        setRevision((v) => v + 1);
      }}
    />}
  </>;
}
