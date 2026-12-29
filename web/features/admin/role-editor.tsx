import { useEffect, useRef, useState, type FormEvent } from "react";
import { Dialog } from "@/components/dialog";
import { api, type Named } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import {
  parsePermissionAmount, permissionGroups, permissionKey, preparePermissions, selectPermissions,
  type PermissionConstraints, type PermissionDefinition, type PermissionDiff, type PermissionDisplay, type Role, type RoleCatalog,
} from "@/lib/rbac";
import { useRbacData } from "./rbac-data";
import { PermissionText, RiskWarnings } from "./permission-display";
import { confirmDialog } from "@/lib/confirm";

export type RoleEdit = { mode: "create" } | { mode: "edit" | "copy"; role: Role };

function GroupCheckbox({ title, total, count, onChange }: {
  title: string; total: number; count: number; onChange: (checked: boolean) => void;
}) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = count > 0 && count < total;
  }, [count, total]);
  return <label className="form-choice">
    <input ref={ref} type="checkbox" checked={count === total} onChange={(event) => onChange(event.target.checked)} />
    {title} ({count}/{total})
  </label>;
}

function ConstraintFields({ permission, value, branches, onChange }: {
  permission: PermissionDefinition; value: PermissionConstraints; branches: Named[];
  onChange: (next: PermissionConstraints) => void;
}) {
  const supports = permission.supportsConstraints ?? [];
  const branchIds = value.branchIds ?? [];
  let amountError = "";
  try {
    parsePermissionAmount(value.maxAmount ?? "");
  } catch (error) {
    amountError = (error as Error).message;
  }
  const hasUnlistedBranch = branchIds.some((id) => !branches.some((branch) => branch.id === id));
  return <details className="rbac-constraints">
    <summary>Batasan izin</summary>
    <div className="rbac-fields">
      {supports.includes("branchIds") && <fieldset className="permissions-field">
        <legend>Cabang</legend>
        <p className="muted">Biarkan kosong agar izin berlaku di semua cabang yang dapat diakses pengguna.</p>
        <div className="form-choices">
          {branches.map((branch) => <label key={branch.id} className="form-choice">
            <input type="checkbox" checked={branchIds.includes(branch.id)} onChange={(event) =>
              onChange({ ...value, branchIds: event.target.checked ? [...branchIds, branch.id] : branchIds.filter((id) => id !== branch.id) })} />
            {branch.name}
          </label>)}
        </div>
        {hasUnlistedBranch && <p className="muted">Batasan cabang yang tidak ada dalam pilihan tetap disertakan.</p>}
        {!branches.length && !hasUnlistedBranch && <p className="muted">Belum ada cabang untuk dipilih.</p>}
      </fieldset>}
      {supports.includes("maxAmount") && <label className="form-field">
        <span>Batas nominal (Rp)</span>
        <input inputMode="decimal" aria-invalid={!!amountError} value={value.maxAmount ?? ""} placeholder="Tanpa batas"
          onChange={(event) => onChange({ ...value, maxAmount: event.target.value })} />
        {amountError && <span className="field-error">{amountError}</span>}
      </label>}
      {supports.includes("ownOnly") && <label className="form-choice">
        <input type="checkbox" checked={value.ownOnly ?? false} onChange={(event) => onChange({ ...value, ownOnly: event.target.checked })} />
        Hanya data yang dibuat sendiri
      </label>}
      {supports.includes("hideCost") && <label className="form-choice">
        <input type="checkbox" checked={value.hideCost ?? false} onChange={(event) => onChange({ ...value, hideCost: event.target.checked })} />
        Sembunyikan harga pokok dan margin
      </label>}
    </div>
  </details>;
}

function DiffDetails({ diff, original }: { diff: PermissionDiff; original: Map<string, PermissionDisplay> }) {
  const added = diff.added ?? [];
  const removed = diff.removed ?? [];
  const modified = diff.modified ?? [];
  return <>
    {!(added.length || removed.length || modified.length) && <p className="muted">Tidak ada perubahan izin.</p>}
    {!!added.length && <><h4>Bertambah ({added.length})</h4><ul className="plain-list">
      {added.map((item) => <li key={item.key}><PermissionText permission={item} /></li>)}
    </ul></>}
    {!!removed.length && <><h4>Berkurang ({removed.length})</h4><ul className="plain-list">
      {removed.map((item) => <li key={item.key}><PermissionText permission={item} /></li>)}
    </ul></>}
    {!!modified.length && <><h4>Batasan berubah ({modified.length})</h4><ul className="plain-list">
      {modified.map((item) => {
        const after = "after" in item ? item.after : item;
        const before = "before" in item ? item.before : original.get(after.key);
        return <li key={after.key}>
          {before && <><strong>Sebelum</strong> <PermissionText permission={before} /><br /></>}
          <strong>Sesudah</strong> <PermissionText permission={after} />
        </li>;
      })}
    </ul></>}
    <RiskWarnings pairs={diff.riskyPairs} empty={false} />
  </>;
}

export function RoleEditor({ edit, catalog, branches, onClose, onSaved }: {
  edit: RoleEdit; catalog: RoleCatalog; branches: Named[]; onClose: () => void; onSaved: (warnings: string[]) => void;
}) {
  const role = "role" in edit ? edit.role : undefined;
  const copying = edit.mode === "copy";
  const definitions = new Map(catalog.permissions.map((permission) => [permission.key, permission]));
  const [selected, setSelected] = useState(() => new Map<string, PermissionConstraints>((role?.permissions ?? []).map((permission) => {
    const constraints = permission.constraints ?? {};
    return [permissionKey(permission), { ...constraints, maxAmount: constraints.maxAmount ? formatDecimal(constraints.maxAmount) : undefined }];
  })));
  const retained = useRef(new Map(selected));
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [code, setCode] = useState("");
  const [name, setName] = useState(copying ? "" : role?.name ?? "");
  const [description, setDescription] = useState(role?.description ?? "");
  const [reason, setReason] = useState("");
  const unknown = [...selected.keys()].some((key) => !definitions.has(key));
  let body: string | undefined;
  let problem = "";
  try {
    if (unknown) throw new Error("Sebagian izin peran tidak tersedia di registri. Muat ulang sebelum menyimpan.");
    body = JSON.stringify({ ...(edit.mode === "edit" && { roleId: edit.role.id }), permissions: preparePermissions(selected) });
  } catch (failure) {
    problem = (failure as Error).message;
  }
  const preview = useRbacData<PermissionDiff>(body ? "/roles/preview-diff" : null, body);
  const path = role ? `/roles/${encodeURIComponent(role.id)}` : "/roles";
  const groups = permissionGroups(catalog, query);
  const original = new Map((role?.permissions ?? []).map((grant) => {
    const key = permissionKey(grant);
    const definition = definitions.get(key);
    return [key, { ...grant, key, label: grant.label || definition?.label || "", sensitive: grant.sensitive ?? definition?.sensitive }];
  }));
  const diff = preview.data;

  function choose(keys: string[], checked: boolean) {
    setSelected((current) => selectPermissions(current, keys, checked, retained.current));
  }

  function changeConstraints(key: string, constraints: PermissionConstraints) {
    retained.current.set(key, constraints);
    setSelected((current) => new Map(current).set(key, constraints));
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || !body || !preview.data) return;
    if (!name.trim() || !reason.trim() || (edit.mode !== "edit" && !code.trim())) {
      setError("Isi kode peran baru, nama, dan alasan yang diperlukan.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await api<{ warnings?: { label: string }[] }>(copying ? `${path}/copy` : path, {
        method: edit.mode === "edit" ? "PUT" : "POST",
        body: JSON.stringify({
          ...(edit.mode !== "edit" && { code: code.trim() }),
          name: name.trim(), description: description.trim(), reason: reason.trim(),
          ...(!copying && { permissions: preparePermissions(selected) }),
        }),
      });
      onSaved(result.warnings?.map((warning) => warning.label) ?? []);
    } catch (failure) {
      setError((failure as Error).message);
      setBusy(false);
    }
  }

  const initial = useRef(body);
  const dirty = !!reason || !!code || name !== (copying ? "" : role?.name ?? "")
    || description !== (role?.description ?? "") || body !== initial.current;
  async function close() {
    if (!dirty || await confirmDialog("Buang perubahan peran yang belum disimpan?")) onClose();
  }

  return <Dialog className="rbac-dialog" title={copying ? `Salin peran ${role?.name}` : role ? `Ubah peran ${role.name}` : "Tambah peran"}
    onClose={close} busy={busy}>
    <form onSubmit={save}>
      <div className="rbac-fields rbac-dialog-content">
        <fieldset className="form-fields permissions-field" disabled={busy}>
          {edit.mode !== "edit" && <label className="form-field"><span>Kode peran *</span><input required value={code} onChange={(event) => setCode(event.target.value)} /></label>}
          <label className="form-field"><span>Nama peran *</span><input required value={name} onChange={(event) => setName(event.target.value)} /></label>
          <label className="form-field wide"><span>Deskripsi</span><textarea rows={2} value={description} onChange={(event) => setDescription(event.target.value)} /></label>
          <label className="form-field wide"><span>Alasan perubahan *</span><input required value={reason} onChange={(event) => setReason(event.target.value)} /></label>
        </fieldset>
        {!copying && <fieldset className="permissions-field" disabled={busy}>
          <legend>Izin peran</legend>
          <label className="form-field"><span>Cari izin</span><input type="search" value={query} onChange={(event) => setQuery(event.target.value)} /></label>
          <p className="muted">{selected.size} izin dipilih</p>
          {!groups.length && <p className="muted">Tidak ada izin yang cocok.</p>}
          {groups.map((group) => <details className="rbac-module" key={group.key} open={query.trim() ? true : undefined}>
            <summary>{group.label} ({group.permissions.filter(({ key }) => selected.has(key)).length}/{group.permissions.length})</summary>
            <fieldset className="permissions-field">
              <legend className="sr-only">{group.label}</legend>
              <GroupCheckbox title={query.trim() ? "Pilih semua hasil pencarian" : "Pilih semua izin di modul ini"}
                total={group.permissions.length} count={group.permissions.filter(({ key }) => selected.has(key)).length}
                onChange={(checked) => choose(group.permissions.map(({ key }) => key), checked)} />
              {group.permissions.map((permission) => {
                const value = selected.get(permission.key);
                return <div className="rbac-grant" key={permission.key}>
                  <label className="form-choice">
                    <input type="checkbox" checked={!!value} onChange={(event) => choose([permission.key], event.target.checked)} />
                    <PermissionText permission={permission} />
                  </label>
                  <p className="muted">{permission.description}</p>
                  {!!value && !!permission.supportsConstraints?.length && <ConstraintFields permission={permission} value={value} branches={branches}
                    onChange={(constraints) => changeConstraints(permission.key, constraints)} />}
                </div>;
              })}
            </fieldset>
          </details>)}
        </fieldset>}
        <section className="rbac-preview" aria-label="Pratinjau perubahan izin">
          <h3>Pratinjau perubahan izin</h3>
          {preview.loading && <p className="muted" role="status">Memuat pratinjau…</p>}
          {problem && <p className="form-message" role="alert">{problem}</p>}
          {preview.error && <p className="form-message" role="alert">{preview.error} <button type="button" className="button" onClick={preview.retry}>Coba lagi</button></p>}
          {diff && <DiffDetails diff={diff} original={original} />}
        </section>
        {error && <p className="form-message" role="alert">{error}</p>}
      </div>
      <footer className="form-footer">
        {dirty && <span className="badge warn">Belum disimpan</span>}
        {diff && <span className="muted" role="status">
          {diff.added?.length ?? 0} bertambah, {diff.removed?.length ?? 0} berkurang, {diff.modified?.length ?? 0} batasan berubah
        </span>}
        <button type="button" className="button" onClick={close} disabled={busy}>Tutup</button>
        <button type="submit" className="button primary" disabled={busy || !preview.data}>{busy ? "Menyimpan…" : copying ? "Salin peran" : "Simpan"}</button>
      </footer>
    </form>
  </Dialog>;
}
