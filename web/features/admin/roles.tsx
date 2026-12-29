import { useState, type ReactNode, useCallback } from "react";
import { ResourceList, type Row } from "@/components/resource-list";
import { DetailSection } from "@/components/detail-layout";
import { Dialog } from "@/components/dialog";
import { useSession } from "@/components/session";
import { DataTable } from "@/components/table";
import { auditActionLabel } from "@/lib/audit-actions";
import { has, type Named } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import type { Screen } from "@/lib/navigation";
import { permissionKey, type Role, type RoleCatalog } from "@/lib/rbac";
import { choices, pairs, q } from "@/lib/screen-fields";
import { PermissionText, RiskWarnings } from "./permission-display";
import { useRbacData } from "./rbac-data";
import { RoleEditor, type RoleEdit } from "./role-editor";
import { toast } from "@/lib/toast";
import { Toast } from "@/components/toast";

export function AccessSelection({ roles, catalog, assigned }: { roles: Role[]; catalog: RoleCatalog; assigned: string[] }) {
  const [selected, setSelected] = useState(assigned);
  const effective = new Set(roles.filter((role) => selected.includes(role.id))
    .flatMap((role) => role.permissions ?? []).map(permissionKey));
  return <fieldset className="form-field wide permissions-field">
    <legend>Peran</legend>
    <div className="form-choices">
      {roles.length ? roles.map((role) => <label key={role.id} className="form-choice">
        <input type="checkbox" name="roleIds" value={role.id} checked={selected.includes(role.id)}
          onChange={(event) => {
            const checked = event.currentTarget.checked;
            setSelected((current) => checked ? [...current, role.id] : current.filter((id) => id !== role.id));
          }} />
        {role.name}
      </label>) : <span className="muted">Belum ada peran.</span>}
    </div>
    <RiskWarnings pairs={(catalog.riskyPairs ?? []).filter((pair) =>
      effective.has(permissionKey(pair.left)) && effective.has(permissionKey(pair.right)))} empty={false} />
  </fieldset>;
}

type RoleSnapshot = Role | { role: Role };

type RoleAuditEntry = {
  id: string;
  actorEmail?: string;
  action: string;
  reason?: string;
  createdAt: string;
  before?: RoleSnapshot | null;
  after?: RoleSnapshot | null;
};

function RolePermissions({ role, catalog, branches }: { role: Role; catalog?: RoleCatalog; branches: Named[] }) {
  const definitions = new Map(catalog?.permissions.map((permission) => [permission.key, permission]));
  const rows = (role.permissions ?? []).flatMap((grant) => {
    const key = permissionKey(grant);
    const definition = definitions.get(key);
    const label = grant.label || definition?.label;
    return label ? [{ ...grant, id: key, key, label, moduleLabel: definition?.moduleLabel, sensitive: grant.sensitive ?? definition?.sensitive }] : [];
  }).sort((left, right) => (left.moduleLabel ?? "").localeCompare(right.moduleLabel ?? "", "id"));
  return rows.length ? <DataTable title="Izin peran" rows={rows} columns={[
    { key: "label", label: "Izin", render: (row) => <PermissionText permission={row} branches={branches} /> },
    ...(catalog ? [{ key: "moduleLabel", label: "Modul", render: (row: typeof rows[number]) => row.moduleLabel ?? "—" }] : []),
  ]} /> : <p className="muted">{role.permissions?.length ? "Label izin tidak tersedia." : "Peran ini belum memiliki izin."}</p>;
}

function RoleAudit({ role, catalog, branches, onClose }: {
  role: Role; catalog?: RoleCatalog; branches: Named[]; onClose: () => void;
}) {
  const audit = useRbacData<{ data: RoleAuditEntry[] | null }>(`/roles/${encodeURIComponent(role.id)}/audit`);
  return <Dialog title={`Riwayat perubahan ${role.name}`} className="rbac-dialog" onClose={onClose}>
    <div className="rbac-fields rbac-dialog-content">
      {audit.loading && <p className="muted" role="status">Memuat riwayat perubahan…</p>}
      {audit.error && <p className="form-message" role="alert">{audit.error} <button className="button" type="button" onClick={audit.retry}>Coba lagi</button></p>}
      {audit.data && (audit.data.data?.length ? <DataTable rows={audit.data.data} title="Riwayat perubahan peran" columns={[
        { key: "createdAt", label: "Waktu (WIB)", render: (row) => showDate(row.createdAt, true) },
        { key: "actorEmail", label: "Pengguna", render: (row) => row.actorEmail || "—" },
        { key: "action", label: "Perubahan", render: (row) => auditActionLabel(row.action) },
        { key: "reason", label: "Alasan", render: (row) => row.reason || "—" },
        { key: "after", label: "Rincian", render: (row) => row.before || row.after ? <details>
          <summary>Lihat perubahan</summary>
          {([["Sebelum", row.before], ["Sesudah", row.after]] as const).map(([title, data]) => {
            if (!data) return null;
            const snapshot = "role" in data ? data.role : data;
            return <section key={title}>
            <h4>{title}</h4>
            {snapshot.name && <p>{snapshot.name}</p>}
            {snapshot.description && <p>{snapshot.description}</p>}
            {Array.isArray(snapshot.permissions) && <ul className="plain-list">{snapshot.permissions.map((grant) => {
              if (!grant || typeof grant !== "object") return null;
              const key = permissionKey(grant);
              const definition = catalog?.permissions.find((item) => item.key === key);
              const label = grant.label || definition?.label;
              return label ? <li key={key}><PermissionText permission={{ ...grant, key, label, sensitive: grant.sensitive ?? definition?.sensitive }} branches={branches} /></li> : null;
            })}</ul>}
            </section>;
          })}
        </details> : "—" },
      ]} /> : <p className="muted">Belum ada riwayat perubahan.</p>)}
    </div>
  </Dialog>;
}

export function RoleList({ screen, toolbar, canEdit }: { screen: Screen; toolbar: ReactNode; canEdit: boolean }) {
  const user = useSession();
  const catalog = useRbacData<RoleCatalog>("/rbac/registry");
  const branchList = useRbacData<{ data: Named[] | null }>(canEdit && has(user, "branches:view") ? "/branches" : null);
  const branches = branchList.data?.data ?? user.branches;
  const [edit, setEdit] = useState<RoleEdit>();
  const [audit, setAudit] = useState<Role>();
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);
  const roleInfo = pairs({ name: "Nama peran", code: "Kode", description: "Deskripsi" });
  const canOpenEditor = canEdit && !!catalog.data && !branchList.loading;

  function openEditor(next: RoleEdit) {
    setNotice("");
    setEdit(next);
  }

  return <>
    <Toast message={notice} onShown={clearNotice} />
    {(catalog.error || branchList.error) && <p className="form-message" role="alert">
      {catalog.error || branchList.error} <button type="button" className="button" onClick={catalog.error ? catalog.retry : branchList.retry}>Coba lagi</button>
    </p>}
    <ResourceList key={revision} screen={screen} config={{
      endpoint: "/roles", item: "Peran", toolbar,
      filters: [q(), { key: "isSystem", label: "Semua jenis peran", options: choices({ true: "Bawaan", false: "Kustom" }) }],
      columns: [...roleInfo, { key: "permissions", label: "Jumlah izin", numeric: true, render: (row) =>
        Array.isArray(row.permissions) ? row.permissions.length : 0 }],
      details: [...roleInfo, ...pairs({ isSystem: "Peran bawaan" })],
      onCreate: canOpenEditor ? () => openEditor({ mode: "create" }) : undefined,
      detailContent: (row: Row) => {
        const role = row as Role;
        return <DetailSection title="Izin peran">
          <div className="inline-actions rbac-detail-actions">
            {canEdit && <>
              <button type="button" className="button primary" disabled={!canOpenEditor} onClick={() => openEditor({ mode: "edit", role })}>Ubah peran</button>
              <button type="button" className="button" disabled={!canOpenEditor} onClick={() => openEditor({ mode: "copy", role })}>Salin peran</button>
            </>}
            <button type="button" className="button" onClick={() => setAudit(role)}>Riwayat perubahan</button>
          </div>
          <RolePermissions role={role} catalog={catalog.data} branches={branches} />
          <RiskWarnings pairs={role.riskyPairs} empty={false} />
        </DetailSection>;
      },
    }} />
    {edit && catalog.data && <RoleEditor edit={edit} catalog={catalog.data} branches={branches} onClose={() => setEdit(undefined)}
      onSaved={(warnings) => {
        if (warnings.length) toast(warnings.join(" · "), "warn");
        else setNotice("Peran tersimpan.");
        setEdit(undefined);
        setRevision((current) => current + 1);
      }} />}
    {audit && <RoleAudit role={audit} catalog={catalog.data} branches={branches} onClose={() => setAudit(undefined)} />}
  </>;
}
