"use client";

import { permissionActions, permissionResources, readableCode } from "@/lib/display-labels";
import { showDate } from "@/lib/business-date";
import { useEffect, useState } from "react";
import { KeyRound, Plus, ShieldAlert } from "lucide-react";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { useSession } from "@/components/session";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { SecretDialog } from "./secret-dialog";
import { confirmDialog } from "@/lib/confirm";

type Token = {
  id: string; name: string; prefix: string; userName: string; scopes: string[]; branchNames: string[];
  status: "active" | "expired" | "revoked"; expiresAt: string | null; lastUsedAt: string | null;
};
const statuses = { active: { label: "Aktif", tone: "good" }, expired: { label: "Kedaluwarsa", tone: "warn" }, revoked: { label: "Dicabut", tone: "bad" } } as const;
const when = (value: string | null) => showDate(value ?? "", true);

export function ApiTokensScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Token[]>();
  const [resources, setResources] = useState<Record<string, string>>({});
  const [creating, setCreating] = useState(false);
  const [secret, setSecret] = useState("");
  const [problem, setProblem] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Token[] }>("/api-tokens")
      .then((result) => { setRows(result.data ?? []); setProblem(""); })
      .catch((failure: unknown) => { setRows([]); setProblem((failure as Error).message); });
  }, [revision]);
  useEffect(() => {
    api<{ resources: { key: string; label: string }[] }>("/roles/resources")
      .then((result) => setResources(Object.fromEntries((result.resources ?? []).map((entry) => [entry.key, entry.label]))))
      .catch(() => undefined);
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const scopeLabel = (scope: string) => {
    const [resource, action] = scope.split(":");
    return `${resources[resource] ?? permissionResources[resource] ?? readableCode(resource)} · ${permissionActions[action] ?? readableCode(action ?? "")}`;
  };

  async function revoke(row: Token) {
    if (!await confirmDialog(`Cabut token "${row.name}"? Aplikasi yang memakainya langsung ditolak.`)) return;
    try { await api(`/api-tokens/${encodeURIComponent(row.id)}/revoke`, { method: "POST" }); setRevision((current) => current + 1); }
    catch (failure) { setProblem((failure as Error).message); }
  }

  return <>
    <PageHeader title={screen.title}>
      {has(user, "admin_settings:create") && <button type="button" className="button primary" onClick={() => setCreating(true)}><Plus /> Buat token</button>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!rows ? <EmptyState icon={KeyRound} title="Memuat token…" />
      : rows.length === 0 ? <EmptyState icon={KeyRound} title="Belum ada token API" description="Token memberi aplikasi lain akses terbatas, tanpa kata sandi Anda." />
        : <DataTable rows={rows} title="Token API" columns={[
          { key: "name", label: "Nama", render: (row) => row.name },
          { key: "prefix", label: "Awalan", render: (row) => <code>{row.prefix}…</code> },
          { key: "userName", label: "Pemilik", render: (row) => row.userName },
          { key: "scopes", label: "Hak akses", render: (row) => <span title={row.scopes.map(scopeLabel).join("\n")}>{row.scopes.length} izin</span> },
          { key: "branchNames", label: "Cabang", render: (row) => row.branchNames.join(", ") },
          { key: "expiresAt", label: "Berlaku sampai", render: (row) => when(row.expiresAt) },
          { key: "lastUsedAt", label: "Terakhir dipakai", render: (row) => when(row.lastUsedAt) },
          { key: "status", label: "Status", render: (row) => <Status tone={statuses[row.status].tone}>{statuses[row.status].label}</Status> },
          { key: "actions", label: "Aksi", render: (row) => row.status === "active" && has(user, "admin_settings:cancel")
            ? <button type="button" className="button" onClick={() => void revoke(row)}>Cabut</button> : "—" },
        ]} />}
    {creating && <DocumentForm title="Buat token API" submitLabel="Buat token"
      description="Token hanya bisa memakai hak dan cabang yang Anda miliki sendiri."
      fields={[
        { name: "name", label: "Nama", required: true },
        { name: "expiresAt", label: "Berlaku sampai", kind: "date", hint: "Kosong berarti sampai dicabut." },
        { name: "branchIds", label: "Cabang", kind: "multi", options: user.branches.map((branch) => ({ value: branch.id, label: branch.name })) },
        { name: "scopes", label: "Hak akses", kind: "multi", options: user.permissions.map((scope) => ({ value: scope, label: scopeLabel(scope) })) },
      ]}
      onClose={() => setCreating(false)}
      onSave={async (values) => {
        const { data } = await api<{ data: { token: string } }>("/api-tokens", { method: "POST", body: JSON.stringify(values) });
        setCreating(false);
        setSecret(data.token);
        setRevision((current) => current + 1);
      }} />}
    {secret && <SecretDialog title="Token API baru" secret={secret} onClose={() => setSecret("")} />}
  </>;
}
