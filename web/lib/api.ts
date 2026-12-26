export type Named = { id: string; code: string; name: string };
export type SessionUser = {
  id: string;
  name: string;
  email: string;
  permissions: string[];
  branches: Named[];
  branchIds: string[];
};

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message);
  }
}

export async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
  let response: Response;
  try {
    const headers = new Headers(options.headers);
    if (options.body) headers.set("Content-Type", "application/json");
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
      (response.status >= 500 ? "Layanan API sedang tidak tersedia." : "Respons API tidak dapat dibaca."));
  }
  return result as T;
}

export function has(user: SessionUser, permission: string | string[]) {
  const permissions = Array.isArray(permission) ? permission : [permission];
  return permissions.some((item) => user.permissions.includes(item));
}
