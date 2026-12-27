import { compareDecimal } from "./decimal.ts";

export const operatorLabels = { eq: "Sama dengan", contains: "Mengandung", between: "Antara", is_empty: "Kosong" };
export type ListRule = { field: string; op: keyof typeof operatorLabels; value?: string; valueTo?: string };
export type ListField = { key: string; label: string; kind?: "number" | "date" | "boolean"; options?: { value: string; label: string }[] };

export function operators(field: ListField) {
  if (field.options || field.kind === "boolean") return ["eq", "is_empty"] as const;
  return field.kind ? ["eq", "between", "is_empty"] as const : ["eq", "contains", "between", "is_empty"] as const;
}

function isDate(value: string) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function apiListRules(rules: ListRule[]): ListRule[] {
  return rules.map((rule) => {
    if (!rule.field.endsWith("At") || !rule.value || (rule.op !== "eq" && rule.op !== "between")) return rule;
    return { field: rule.field, op: "between", value: `${rule.value}T00:00:00+07:00`,
      valueTo: `${rule.valueTo ?? rule.value}T23:59:59.999999+07:00` };
  });
}

export function parseRules(raw: string | null, fields: ListField[]): ListRule[] {
  try {
    const rules: unknown = JSON.parse(raw ?? "[]");
    if (!Array.isArray(rules)) return [];
    return rules.slice(0, 20).flatMap((rule): ListRule[] => {
      const field = fields.find((candidate) => candidate.key === rule?.field);
      if (!field || !operators(field).some((operator) => operator === rule.op)) return [];
      if (rule.op === "is_empty") return [{ field: field.key, op: rule.op }];
      const valid = (value: unknown): value is string => typeof value === "string" && value.trim() !== ""
        && (field.kind !== "number" || /^-?\d+(\.\d+)?$/.test(value))
        && (field.kind !== "date" || isDate(value))
        && (field.kind !== "boolean" || value === "true" || value === "false");
      if (!valid(rule.value) || (rule.op === "between" && !valid(rule.valueTo))) return [];
      return [{ field: field.key, op: rule.op, value: rule.value.trim(), ...(rule.op === "between" ? { valueTo: rule.valueTo.trim() } : {}) }];
    });
  } catch {
    return [];
  }
}

const collator = new Intl.Collator("id", { numeric: true, sensitivity: "base" });
export function compareListValues(a: unknown, b: unknown, kind?: ListField["kind"]) {
  const first = String(a ?? "");
  const second = String(b ?? "");
  if (kind === "number" && first && second) return compareDecimal(first, second);
  return collator.compare(first, second);
}

export function matchesListRules(row: Record<string, unknown>, rules: ListRule[], fields: ListField[]) {
  return rules.every(({ field, op, value, valueTo }) => {
    const raw = row[field];
    const kind = fields.find((entry) => entry.key === field)?.kind;
    if (op === "is_empty") return raw == null || raw === "";
    if (raw == null || raw === "") return false;
    const cell = kind === "date" ? String(raw).slice(0, 10) : raw;
    if (op === "contains") return String(cell).toLocaleLowerCase("id").includes((value ?? "").toLocaleLowerCase("id"));
    if (op === "eq") return compareListValues(cell, value, kind) === 0;
    return compareListValues(cell, value, kind) >= 0 && compareListValues(cell, valueTo, kind) <= 0;
  });
}

export const serverListFields: Record<string, { filter: string; sort: string }> = {
  "/items": { filter: "sku name itemType active brand barcode createdAt updatedAt", sort: "sku name itemType active createdAt updatedAt" },
  "/parties": { filter: "code name branchId isCustomer isSupplier active email phone createdAt updatedAt", sort: "code name active createdAt updatedAt" },
  "/accounts": { filter: "code name rootType isGroup active createdAt updatedAt", sort: "code name rootType active createdAt updatedAt" },
  "/warehouses": { filter: "code name branchId type active createdAt updatedAt", sort: "code name type active createdAt updatedAt" },
  "/sales-orders": { filter: "docNumber status branchId customerId docDate grandTotal createdAt updatedAt", sort: "docNumber docDate status grandTotal createdAt updatedAt" },
  "/delivery-notes": { filter: "docNumber status branchId customerId docDate createdAt updatedAt", sort: "docNumber docDate status createdAt updatedAt" },
  "/sales-invoices": { filter: "docNumber status branchId customerId docDate dueDate grandTotal createdAt updatedAt", sort: "docNumber docDate dueDate status grandTotal createdAt updatedAt" },
  "/purchase-orders": { filter: "number status branchId supplierId docDate neededDate grandTotal createdAt updatedAt", sort: "number docDate neededDate status grandTotal createdAt updatedAt" },
  "/goods-receipts": { filter: "number status branchId supplierId docDate createdAt updatedAt", sort: "number docDate status createdAt updatedAt" },
  "/vendor-bills": { filter: "number vendorBillNo status branchId supplierId docDate dueDate grandTotal createdAt updatedAt", sort: "number docDate dueDate status grandTotal createdAt updatedAt" },
};
