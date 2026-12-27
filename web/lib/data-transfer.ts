import { ApiError, has, type SessionUser } from "./api";

export type TransferColumn = { key: string; label: string; required: boolean };
export type FileFormat = "csv" | "xlsx";
export type ExportScope = "all" | "filtered" | "template";

export const exports = {
  items: { permission: "items:export", filters: ["q", "itemType", "categoryId", "active"] },
  parties: { permission: "contacts:export", filters: ["q", "branchId", "isCustomer", "isSupplier", "active"] },
  accounts: { permission: "accounting:export", filters: ["q", "rootType", "active"] },
  warehouses: { permission: "inventory:export", filters: ["q", "branchId", "type", "active"] },
  stock_balances: { permission: "inventory:export", filters: ["q", "branchId", "warehouseId"] },
  fixed_assets: { permission: "accounting:export", filters: ["q", "branchId", "status", "categoryId"] },
  employees: { permission: "hr_payroll:view", filters: ["q", "branchId", "departmentId", "active"] },
};

export type ExportEntity = keyof typeof exports;

export const importPermissions: Record<string, string[]> = {
  items: ["items:create"],
  parties: ["contacts:create"],
  accounts: ["accounting:create", "accounting:post"],
  warehouses: ["inventory:create"],
  stock_opening: ["inventory:create"],
  finance_opening: ["accounting:post"],
  purchase_orders: ["purchase_orders:create"],
};

export function canImportKind(user: SessionUser, kind: string) {
  if (kind === "purchase_orders") return has(user, importPermissions.purchase_orders);
  return has(user, "admin_settings:view") && has(user, "admin_settings:create") && has(user, importPermissions[kind] ?? []);
}

export async function downloadFile(path: string, filename: string) {
  let response: Response;
  try {
    response = await fetch(`/api${path}`, { cache: "no-store" });
  } catch {
    throw new ApiError(0, "API tidak dapat dijangkau. Coba lagi setelah layanan aktif.");
  }
  if (!response.ok) {
    if (response.status === 401) window.location.replace("/login");
    const result = await response.json().catch(() => null);
    throw new ApiError(response.status, result?.error?.message ?? "Berkas gagal diunduh.");
  }
  const href = URL.createObjectURL(await response.blob());
  const link = document.createElement("a");
  link.href = href;
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
}
