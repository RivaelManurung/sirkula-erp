import { useEffect, useState, type ReactNode } from "react";
import { Check, Minus } from "lucide-react";
import { ResourceList, str, type Edit, type Row } from "@/components/resource-list";
import { api, type Named } from "@/lib/api";
import type { Screen } from "@/lib/navigation";
import { choices, field, pairs, q, reason } from "@/lib/screen-fields";

type Permission = { resource: string; action: string };
type RiskPair = { id: string; label: string; left: Permission; right: Permission };
export type Role = Named & {
  permissions: Permission[];
};
export type RoleCatalog = {
  resources: { key: string; label: string }[];
  actions: string[];
  riskyPairs: RiskPair[];
};

const actionLabels: Record<string, string> = {
  view: "Lihat", create: "Buat atau ubah", post: "Posting", approve: "Setujui", cancel: "Batalkan", export: "Ekspor",
};

function permissionKey(permission: Permission) {
  return `${permission.resource}:${permission.action}`;
}

function selectedRisks(selected: Set<string>, pairs: RiskPair[]) {
  return pairs.filter((pair) => selected.has(permissionKey(pair.left)) && selected.has(permissionKey(pair.right)));
}

export function RiskWarnings({ pairs, empty = true }: { pairs: unknown; empty?: boolean }) {
  const list = Array.isArray(pairs) ? pairs as RiskPair[] : [];
  return list.length ? <ul className="plain-list" aria-label="Pasangan hak berisiko">
    {list.map((pair) => <li key={pair.id}>{pair.label}</li>)}
  </ul> : empty ? <span className="muted">Tidak ada pasangan hak berisiko.</span> : null;
}

function RiskNotice({ pairs }: { pairs: RiskPair[] }) {
  return <div className="role-risk" role="status">
    {!!pairs.length && <><strong>Pasangan hak berisiko</strong><RiskWarnings pairs={pairs} empty={false} /></>}
  </div>;
}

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
    <RiskNotice pairs={selectedRisks(effective, catalog.riskyPairs ?? [])} />
  </fieldset>;
}

function PermissionMatrix({ catalog, permissions, editable = false }: {
  catalog: RoleCatalog;
  permissions: Permission[];
  editable?: boolean;
}) {
  const [selected, setSelected] = useState(() => new Set(permissions.map(permissionKey)));

  function choose(key: string, checked: boolean) {
    setSelected((current) => {
      const next = new Set(current);
      if (checked) next.add(key);
      else next.delete(key);
      return next;
    });
  }

  return <div className="role-matrix wide">
    <div className="role-matrix-scroll" tabIndex={0} role="region" aria-label="Matriks hak akses">
      <table>
        <thead><tr>
          <th scope="col">Sumber daya</th>
          {catalog.actions.map((action) => <th key={action} scope="col">{actionLabels[action] ?? action}</th>)}
        </tr></thead>
        <tbody>{catalog.resources.map((resource) => <tr key={resource.key}>
          <th scope="row">{resource.label}</th>
          {catalog.actions.map((action) => {
            const key = permissionKey({ resource: resource.key, action });
            const allowed = selected.has(key);
            return <td key={action}>{editable
              ? <label className="permission-choice">
                <input type="checkbox" name="permissions" value={key} checked={allowed}
                  aria-label={`${resource.label}, ${actionLabels[action] ?? action}`}
                  onChange={(event) => choose(key, event.currentTarget.checked)} />
              </label>
              : <span className="permission-state">
                {allowed ? <Check aria-hidden="true" /> : <Minus aria-hidden="true" />}
                <span className="permission-caption">{allowed ? "Diizinkan" : "Akses ditolak"}</span>
              </span>}
            </td>;
          })}
        </tr>)}</tbody>
      </table>
    </div>
    {editable && <RiskNotice pairs={selectedRisks(selected, catalog.riskyPairs ?? [])} />}
  </div>;
}

export function RoleList({ screen, toolbar, canEdit }: { screen: Screen; toolbar: ReactNode; canEdit: boolean }) {
  const [catalog, setCatalog] = useState<RoleCatalog>();
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    api<RoleCatalog>("/roles/resources", { signal: controller.signal })
      .then((data) => setCatalog(data))
      .catch((failure: Error) => {
        if (!controller.signal.aborted) setError(failure.message);
      });
    return () => controller.abort();
  }, [revision]);

  const matrix = (row: Row) => {
    if (catalog) return <PermissionMatrix catalog={catalog} permissions={Array.isArray(row.permissions) ? row.permissions : []} />;
    return error ? <div className="form-message" role="alert">{error}
      <button type="button" className="button" onClick={() => { setError(""); setRevision((value) => value + 1); }}>Coba lagi</button>
    </div> : <p className="muted" role="status">Memuat matriks hak akses…</p>;
  };

  async function edit(row?: Row): Promise<Edit> {
    const resources = catalog ?? await api<RoleCatalog>("/roles/resources");
    const permissions = Array.isArray(row?.permissions) ? row.permissions : [];
    return {
      title: row ? "Ubah peran" : "Tambah peran",
      path: row ? `/roles/${encodeURIComponent(row.id)}` : "/roles",
      method: row ? "PUT" : "POST",
      fields: [
        ...(!row ? [field("code", "Kode peran", { required: true, hint: "Contoh staf_audit" })] : []),
        field("name", "Nama peran", { required: true, value: row ? str(row, "name") : "" }),
        field("description", "Deskripsi", { kind: "textarea", value: row ? str(row, "description") : "" }),
        field("permissions", "Hak akses", { kind: "multi", render: () =>
          <fieldset className="permissions-field wide"><legend>Hak akses</legend>
            <PermissionMatrix catalog={resources} permissions={permissions} editable />
          </fieldset> }),
        reason(true),
      ],
      mapValues: (values) => ({
        ...values,
        permissions: (values.permissions as string[]).map((key) => {
          const [resource, action] = key.split(":");
          return { resource, action };
        }),
      }),
    };
  }

  const roleInfo = pairs({ name: "Nama peran", code: "Kode", description: "Deskripsi" });
  return <ResourceList key="peran" screen={screen} config={{
    endpoint: "/roles", item: "Peran", toolbar,
    filters: [q(), { key: "isSystem", label: "Semua jenis peran", options: choices({ true: "Bawaan", false: "Kustom" }) }],
    columns: [...roleInfo, { key: "permissions", label: "Jumlah hak", numeric: true, render: (row) =>
      Array.isArray(row.permissions) ? row.permissions.length : 0 }],
    details: [...roleInfo, ...pairs({ isSystem: "Peran bawaan" }),
      { key: "permissions", label: "Matriks hak akses", render: matrix },
      { key: "riskyPairs", label: "Pasangan hak berisiko", render: (row) => <RiskWarnings pairs={row.riskyPairs} /> }],
    create: canEdit ? () => edit() : undefined,
    actions: (row) => canEdit ? [{ label: "Ubah peran", edit: () => edit(row) }] : [],
  }} />;
}
