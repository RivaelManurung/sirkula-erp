import type { Named, SessionUser } from "./api";

export type PermissionConstraints = {
  branchIds?: string[] | null;
  maxAmount?: string | null;
  ownOnly?: boolean;
  hideCost?: boolean;
};

type PermissionRef = { resource: string; action: string };
export type RiskPair = { id: string; label: string; left: PermissionRef; right: PermissionRef };

export type PermissionDefinition = PermissionRef & {
  key: string;
  module: string;
  moduleLabel: string;
  resourceLabel: string;
  actionLabel: string;
  label: string;
  description: string;
  sensitive: boolean;
  supportsConstraints?: (keyof PermissionConstraints)[] | null;
};

export type PermissionDisplay = {
  key: string;
  label: string;
  sensitive?: boolean;
  constraints?: PermissionConstraints | null;
  summary?: string;
};

export type RoleGrant = PermissionRef & Partial<PermissionDisplay>;
export type Role = Named & { description?: string | null; isSystem: boolean; permissions?: RoleGrant[] | null; riskyPairs?: RiskPair[] | null };

export type RoleCatalog = {
  modules: { key: string; label: string; resources: { key: string; label: string; permissions: PermissionDefinition[] }[] }[];
  permissions: PermissionDefinition[];
  riskyPairs?: RiskPair[] | null;
};

export type PermissionDraft = { key: string; constraints?: PermissionConstraints };

export type PermissionDiff = {
  added?: PermissionDisplay[] | null;
  removed?: PermissionDisplay[] | null;
  modified?: (PermissionDisplay | { before: PermissionDisplay; after: PermissionDisplay })[] | null;
  riskyPairs?: RiskPair[] | null;
};

export function permissionKey(permission: PermissionRef & { key?: string }) {
  return permission.key || `${permission.resource}:${permission.action}`;
}

export function permissionMatches(permission: PermissionDefinition, query: string) {
  const term = query.trim().toLocaleLowerCase("id");
  return [permission.label, permission.description, permission.moduleLabel, permission.resourceLabel, permission.actionLabel]
    .some((text) => text?.toLocaleLowerCase("id").includes(term));
}

export function permissionGroups(catalog: RoleCatalog, query: string) {
  return (catalog.modules ?? []).map((module) => ({
    key: module.key,
    label: module.label,
    permissions: module.resources.flatMap((resource) => resource.permissions.filter((permission) => permissionMatches(permission, query))),
  })).filter((module) => module.permissions.length > 0);
}

export function selectPermissions(
  current: ReadonlyMap<string, PermissionConstraints>, keys: string[], selected: boolean,
  retained?: ReadonlyMap<string, PermissionConstraints>,
) {
  const next = new Map(current);
  for (const key of keys) {
    if (!selected) next.delete(key);
    else if (!next.has(key)) next.set(key, retained?.get(key) ?? {});
  }
  return next;
}

/** Nominal bertitik ribuan dan berkoma desimal, disimpan sebagai string desimal kanonis. */
export function parsePermissionAmount(value: string): string | undefined {
  if (!value.trim()) return undefined;
  const match = /^(\d+|\d{1,3}(?:\.\d{3})+)(?:,(\d{1,2}))?$/.exec(value.trim());
  if (!match) throw new Error("Gunakan nominal non-negatif dengan maksimal dua angka desimal, misalnya 10.000.000,50.");
  const units = match[1].replaceAll(".", "").replace(/^0+(?=\d)/, "");
  const fraction = match[2]?.replace(/0+$/, "");
  return fraction ? `${units}.${fraction}` : units;
}

export function preparePermissions(selected: ReadonlyMap<string, PermissionConstraints>): PermissionDraft[] {
  return Array.from(selected, ([key, constraint]) => {
    const constraints: PermissionConstraints = {};
    if (constraint.branchIds?.length) constraints.branchIds = [...new Set(constraint.branchIds)].sort();
    const maxAmount = parsePermissionAmount(constraint.maxAmount ?? "");
    if (maxAmount !== undefined) constraints.maxAmount = maxAmount;
    if (constraint.ownOnly) constraints.ownOnly = true;
    if (constraint.hideCost) constraints.hideCost = true;
    return Object.keys(constraints).length ? { key, constraints } : { key };
  }).sort((left, right) => left.key.localeCompare(right.key));
}

/** Menu memakai izin efektif dari API, termasuk irisan cabang pada izin bersangkutan. */
export function hasScreenPermission(user: SessionUser, required: string[]) {
  return required.some((permission) => {
    if (!user.permissions?.includes(permission)) return false;
    const branches = user.permissionConstraints?.[permission]?.branchIds;
    return !branches?.length || branches.some((branch) => user.branchIds.includes(branch));
  });
}
