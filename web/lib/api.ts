import type { PermissionConstraints } from "./rbac";

export type Named = { id: string; code: string; name: string };
export type SessionUser = {
  id: string;
  name: string;
  email: string;
  permissions: string[];
  permissionConstraints?: Record<string, PermissionConstraints>;
  roles?: Named[];
  branches: Named[];
  branchIds: string[];
};

export class ApiError extends Error {
  readonly status: number;
  readonly details?: unknown;

  constructor(status: number, message: string, details?: unknown) {
    super(message);
    this.status = status;
    this.details = details;
  }
}

export async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
  let response: Response;
  try {
    const headers = new Headers(options.headers);
    if (typeof options.body === "string" && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    response = await fetch(`/api${path}`, { ...options, headers, cache: "no-store" });
  } catch (error) {
    if (options.signal?.aborted) throw error;
    throw new ApiError(0, "API tidak dapat dijangkau. Coba lagi setelah layanan aktif.");
  }
  const result = await response.json().catch(() => null);
  if (!response.ok || result === null) {
    if (response.status === 401 && !path.startsWith("/auth/")) {
      window.location.replace("/login");
    }
    throw new ApiError(response.status, result?.error?.message ??
      (response.status >= 500 ? "Layanan API sedang tidak tersedia." : "Respons API tidak dapat dibaca."), result?.error?.details);
  }
  return result as T;
}

export function has(user: SessionUser, permission: string | string[]) {
  const permissions = Array.isArray(permission) ? permission : [permission];
  return permissions.some((item) => user.permissions.includes(item));
}

export function isSalesRole(user: SessionUser) {
  const roles = user.roles ?? [];
  return roles.length > 0 && roles.every((role) => role.code === "sales");
}

/**
 * Membaca daftar sampai habis. API memotong daftar di 20/50 baris bila tidak diminta,
 * jadi halaman diambil berurutan memakai limit/offset sampai `total` terpenuhi.
 */
export async function apiAll<T extends { id?: string }>(path: string, options: RequestInit = {}): Promise<{ data: T[]; total: number }> {
  const size = 200;
  const [base, search = ""] = path.split("?");
  const rows: T[] = [];
  const seen = new Set<string>();
  for (let offset = 0; ;) {
    const params = new URLSearchParams(search);
    params.set("limit", String(size));
    params.set("offset", String(offset));
    const result = await api<{ data?: T[] | null; total?: number; meta?: { total?: number } }>(`${base}?${params}`, options);
    const page = result.data ?? [];
    if (!Array.isArray(page)) return result as unknown as { data: T[]; total: number };
    // Endpoint yang mengabaikan offset mengirim baris yang sama lagi; berhenti di situ.
    const fresh = page.filter((row) => !row.id || !seen.has(row.id));
    for (const row of fresh) if (row.id) seen.add(row.id);
    rows.push(...fresh);
    offset += page.length;
    const total = result.total ?? result.meta?.total;
    if (!fresh.length || (total === undefined ? page.length !== size : rows.length >= total)) {
      return { data: rows, total: Math.max(total ?? 0, rows.length) };
    }
  }
}
