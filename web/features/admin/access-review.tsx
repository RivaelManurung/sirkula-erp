"use client";

import { useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { ShieldCheck } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { has, type Named } from "@/lib/api";
import { permissionMatches, type PermissionDefinition, type PermissionDisplay, type RoleCatalog } from "@/lib/rbac";
import { names } from "@/lib/screen-fields";
import { PermissionText, RiskWarnings } from "./permission-display";
import { useRbacData } from "./rbac-data";

type EffectiveAccess = {
  user: { id: string; name: string; email: string; active: boolean; roles?: Named[]; branches?: Named[] };
  permissions: (PermissionDefinition & PermissionDisplay & { sourceRoles: string[] })[] | null;
  riskyPairs: RoleCatalog["riskyPairs"];
};

const effectivePath = "/settings/effective-permissions";
const whoCanPath = "/settings/who-can";

function LoadError({ error, retry }: { error: string; retry: () => void }) {
  return <p className="form-message" role="alert">{error} <button type="button" className="button" onClick={retry}>Coba lagi</button></p>;
}

export function EffectiveAccessScreen() {
  const user = useSession();
  const params = useSearchParams();
  const canViewAll = has(user, "admin_settings:view");
  const target = canViewAll ? params.get("user") || user.id : user.id;
  const users = useRbacData<{ data: { id: string; name: string; email: string }[] | null }>(canViewAll ? "/users" : null);
  const access = useRbacData<EffectiveAccess>(`/users/${encodeURIComponent(target)}/effective-permissions`);
  const [query, setQuery] = useState("");
  const [module, setModule] = useState("");
  const effective = access.data;
  const permissions = effective?.permissions ?? [];
  const modules = new Map(permissions.map((permission) => [permission.module, permission.moduleLabel]));
  const activeModule = modules.has(module) ? module : "";
  const rows = permissions.filter((permission) =>
    (!activeModule || permission.module === activeModule) && permissionMatches(permission, query))
    .map((permission) => ({ ...permission, id: permission.key }));
  const people = (users.data?.data ?? []).filter((person) => person.id !== user.id);
  if (effective && target !== user.id && !people.some((person) => person.id === target)) people.push(effective.user);

  return <>
    <PageHeader title="Hak Efektif">
      {canViewAll && <Link className="button" href={whoCanPath}>Siapa yang punya izin?</Link>}
    </PageHeader>
    {canViewAll && <div className="filters">
      <label className="filter-field rbac-filter-wide"><Select aria-label="Pilih pengguna" value={target} onChange={(event) => {
        const next = event.target.value;
        window.history.pushState(null, "", next === user.id ? effectivePath : `${effectivePath}?${new URLSearchParams({ user: next })}`);
        setModule("");
        setQuery("");
      }}>
        <option value={user.id}>Akun saya ({user.name})</option>
        {target !== user.id && !people.some((person) => person.id === target) && <option value={target}>Pengguna terpilih</option>}
        {people.map((person) => <option key={person.id} value={person.id}>{person.name} ({person.email})</option>)}
      </Select></label>
    </div>}
    {users.error && <LoadError error={users.error} retry={users.retry} />}
    {access.loading && <EmptyState icon={ShieldCheck} title="Memuat hak efektif…" />}
    {access.error && <LoadError error={access.error} retry={access.retry} />}
    {effective && <>
      <dl className="detail-grid">
        <div><dt>Pengguna</dt><dd>{effective.user.name} ({effective.user.email})</dd></div>
        <div><dt>Status</dt><dd><Status tone={effective.user.active ? "good" : "bad"}>{effective.user.active ? "Aktif" : "Nonaktif"}</Status></dd></div>
        <div><dt>Peran</dt><dd>{names(effective.user.roles)}</dd></div>
        <div><dt>Cabang</dt><dd>{names(effective.user.branches)}</dd></div>
      </dl>
      <RiskWarnings pairs={effective.riskyPairs} empty={false} />
      {!!permissions.length && <div className="filters">
        <input type="search" aria-label="Cari izin" placeholder="Cari izin" value={query} onChange={(event) => setQuery(event.target.value)} />
        <label className="filter-field"><Select aria-label="Modul" value={activeModule} onChange={(event) => setModule(event.target.value)}>
          <option value="">Semua modul</option>
          {[...modules].map(([key, label]) => <option key={key} value={key}>{label}</option>)}
        </Select></label>
      </div>}
      {rows.length ? <DataTable key={`${target}:${activeModule}:${query}`} title="Daftar hak efektif" rows={rows} columns={[
        { key: "label", label: "Izin", render: (row) => <PermissionText permission={row} branches={effective.user.branches} /> },
        { key: "moduleLabel", label: "Modul", render: (row) => row.moduleLabel },
        { key: "sourceRoles", label: "Diberikan oleh peran", render: (row) => names(row.sourceRoles) },
      ]} /> : <EmptyState icon={ShieldCheck} title={permissions.length ? "Tidak ada izin yang cocok" : "Belum ada izin efektif"} />}
    </>}
  </>;
}

type WhoCanResult = {
  permission: PermissionDisplay;
  data: {
    userId: string; name: string; email: string; roles: Named[]; branches: Named[];
    constraints?: PermissionDisplay["constraints"]; summary: string;
  }[] | null;
};

export function WhoCanScreen() {
  const user = useSession();
  const params = useSearchParams();
  const catalog = useRbacData<RoleCatalog>("/rbac/registry");
  const branchList = useRbacData<{ data: Named[] | null }>(has(user, "branches:view") ? "/branches" : null);
  const branches = branchList.data?.data ?? user.branches;
  const definitions = catalog.data?.permissions ?? [];
  const permission = definitions.find(({ key }) => key === params.get("permission"));
  const branch = branches.find(({ id }) => id === params.get("branchId"));
  const query = params.get("q") ?? "";
  const request = new URLSearchParams();
  if (permission) request.set("permission", permission.key);
  if (branch) request.set("branchId", branch.id);
  if (query.trim()) request.set("q", query.trim());
  const result = useRbacData<WhoCanResult>(permission ? `/rbac/who-can?${request}` : null);

  function update(key: string, value: string) {
    const next = new URLSearchParams(window.location.search);
    if (value) next.set(key, value);
    else next.delete(key);
    window.history.replaceState(null, "", next.size ? `${whoCanPath}?${next}` : whoCanPath);
  }

  const rows = (result.data?.data ?? []).map((entry) => ({ ...entry, id: entry.userId }));
  const resultPermission = result.data?.permission ?? permission;
  return <>
    <PageHeader title="Siapa yang punya izin?">
      <Link className="button" href={effectivePath}>Hak efektif</Link>
    </PageHeader>
    <div className="filters">
      <label className="filter-field rbac-filter-wide"><Select aria-label="Izin" value={permission?.key ?? ""} disabled={!catalog.data} onChange={(event) => update("permission", event.target.value)}>
        <option value="">Pilih izin</option>
        {definitions.map((item) => <option key={item.key} value={item.key}>{item.label}{item.sensitive ? " (sensitif)" : ""}</option>)}
      </Select></label>
      <label className="filter-field"><Select aria-label="Cabang" value={branch?.id ?? ""} onChange={(event) => update("branchId", event.target.value)}>
        <option value="">Semua cabang</option>
        {branches.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
      </Select></label>
      <input type="search" aria-label="Cari nama atau email" placeholder="Cari nama atau email" value={query} onChange={(event) => update("q", event.target.value)} />
    </div>
    {catalog.error && <LoadError error={catalog.error} retry={catalog.retry} />}
    {branchList.error && <LoadError error={branchList.error} retry={branchList.retry} />}
    {(catalog.loading || result.loading) && <EmptyState icon={ShieldCheck} title={catalog.loading ? "Memuat registri izin…" : "Memuat pengguna…"} />}
    {catalog.data && !permission && <EmptyState icon={ShieldCheck} title="Pilih izin untuk melihat pengguna" />}
    {result.error && <LoadError error={result.error} retry={result.retry} />}
    {result.data && resultPermission && (rows.length
      ? <DataTable key={request.toString()} title="Pengguna yang memiliki izin" rows={rows} columns={[
        { key: "name", label: "Pengguna", render: (row) => <Link className="cell-action" href={`${effectivePath}?${new URLSearchParams({ user: row.userId })}`}>{row.name}</Link> },
        { key: "email", label: "Email", render: (row) => row.email },
        { key: "roles", label: "Peran", render: (row) => names(row.roles) },
        { key: "branches", label: "Cabang", render: (row) => names(row.branches) },
        { key: "summary", label: "Izin", render: (row) => <PermissionText permission={{ ...resultPermission, ...row }} branches={row.branches} /> },
      ]} /> : <EmptyState icon={ShieldCheck} title="Tidak ada pengguna yang cocok" />)}
  </>;
}
