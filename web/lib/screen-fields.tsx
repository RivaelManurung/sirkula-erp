import { Status } from "@/components/table";
import type { Field } from "@/components/document-form";
import { str, type Pair, type Row } from "@/components/resource-list";
import type { Named } from "./api";

export const options = (items: Named[]) => items.map(({ id, name }) => ({ value: id, label: name }));
export const choices = (items: Record<string, string>) => Object.entries(items).map(([value, label]) => ({ value, label }));
export const idPath = (base: string, row: Row) => `${base}/${encodeURIComponent(row.id)}`;
export const reason = (required = false): Field => ({ name: "reason", label: "Alasan", kind: "textarea", required });
export const field = (name: string, label: string, extras: Partial<Field> = {}): Field => ({ name, label, ...extras });
export const pairs = (labels: Record<string, string>): Pair[] => Object.entries(labels).map(([key, label]) => ({ key, label }));
export const q = (label = "Cari nama atau kode") => ({ key: "q", label });

export function withValues(fields: Field[], row?: Row) {
  return fields.map((item) => {
    const value = row?.[item.name];
    return typeof value === "string" || typeof value === "number" || typeof value === "boolean"
      ? { ...item, value }
      : item;
  });
}

export const documentStatuses = {
  draft: "Draft", pending_approval: "Menunggu persetujuan", approved: "Disetujui", posted: "Diposting", cancelled: "Dibatalkan",
};

export function statusColumn(key: string, label: string, labels: Record<string, string>, good: string[] = [], bad: string[] = [], warn: string[] = []): Pair {
  return { key, label, render: (row) => {
    const value = String(row[key] ?? "");
    if (!value) return "—";
    return <Status tone={good.includes(value) ? "good" : bad.includes(value) ? "bad" : warn.includes(value) ? "warn" : undefined}>
      {labels[value] ?? value}
    </Status>;
  } };
}

export function names(items: unknown) {
  if (!Array.isArray(items)) return "—";
  return items.map((item) => typeof item === "string" ? item : item?.name).filter(Boolean).join(", ") || "—";
}

export function ids(items: unknown): string[] {
  if (!Array.isArray(items)) return [];
  return items.flatMap((item) => typeof item === "string" ? [item] : typeof item?.id === "string" ? [item.id] : []);
}

export const activeStatus = statusColumn("active", "Status", { true: "Aktif", false: "Nonaktif" }, ["true"], [], ["false"]);

const date = new Intl.DateTimeFormat("id-ID", { dateStyle: "medium", timeZone: "UTC" });
const timestamp = new Intl.DateTimeFormat("id-ID", { dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Jakarta" });

export function dateColumn(key: string, label: string, time = false): Pair {
  return { key, label, render: (row) => {
    const raw = str(row, key);
    if (!raw) return "—";
    const parsed = new Date(raw);
    return Number.isNaN(parsed.valueOf()) ? raw : (time ? timestamp : date).format(parsed);
  } };
}
