"use client";

import { today } from "@/lib/business-date";
import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { DateInput } from "@/components/date-input";
import type { Field } from "@/components/document-form";
import type { Option } from "@/components/filter-bar";
import { MonthInput } from "@/components/month-input";
import { display, ResourceList, str, type ListConfig, type Pair, type Row } from "@/components/resource-list";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { DataTable } from "@/components/table";
import { api, apiAll } from "@/lib/api";
import { formatDecimal, groupTyping, parseIdrQty, formatQty } from "@/lib/decimal";
import { productionScreens } from "@/lib/navigation";
import { field, statusColumn } from "@/lib/screen-fields";

export const mfg = "/mfg";
export const statusLabels = {
  draft: "Draf", active: "Aktif", inactive: "Nonaktif", released: "Dirilis", in_progress: "Berjalan",
  partial: "Sebagian", completed: "Selesai", closed: "Ditutup", cancelled: "Dibatalkan", posted: "Diposting",
  open: "Terbuka", passed: "Lulus", failed: "Gagal", returned: "Diretur", sent: "Dikirim",
  received: "Diterima", converted: "Dikonversi", dismissed: "Diabaikan",
};
export const status = statusColumn("status", "Status", statusLabels, ["active", "passed", "completed", "closed", "posted", "received"],
  ["cancelled", "failed"], ["partial", "in_progress", "sent"]);
export const qty = (key: string, label: string): Pair => ({
  key, label, numeric: true, render: (row) => str(row, key) ? formatQty(str(row, key)) : "—",
});
export const money = (key: string, label: string): Pair => ({
  ...qty(key, label), render: (row) => str(row, key) ? `Rp ${formatDecimal(str(row, key))}` : "—",
});
export const childrenOf = (row: Row, key: string): Row[] => Array.isArray(row[key]) ? row[key] as Row[] : [];
export const rowPath = (endpoint: string, id: string) => `${endpoint}/${encodeURIComponent(id)}`;
export const get = (endpoint: string) => api<{ data: Row }>(endpoint).then(({ data }) => data);
export const list = (endpoint: string) => apiAll<Row>(endpoint).then(({ data }) => data);
export const pathWith = (endpoint: string, values: Record<string, string>) => {
  const query = new URLSearchParams(Object.entries(values).filter(([, value]) => value));
  return query.size ? `${endpoint}?${query}` : endpoint;
};
export const named = (row: Row) => [str(row, "sku") || str(row, "code"), str(row, "name")].filter(Boolean).join(" — ");
export const picks = (rows: Row[], label: (row: Row) => string = named): Option[] =>
  rows.flatMap((row) => label(row) ? [{ value: row.id, label: label(row) }] : []);
export const byBranch = (rows: Row[], branchId: string) =>
  rows.filter((row) => !branchId || !row.branchId || row.branchId === branchId);
export const docLabel = (row: Row) => str(row, "docNo") || str(row, "number") || str(row, "itemSku") || "Draf";
export const itemLabel = (row: Row) => [str(row, "itemSku"), str(row, "itemName")].filter(Boolean).join(" — ");
export const itemOptions = () => list("/items?active=true").then((rows) => rows.filter((row) => row.itemType !== "service"));
export const warehouseOptions = () => list("/warehouses?active=true");
export { today };
export const postingDate = () => field("postingDate", "Tanggal posting", { kind: "date", required: true, value: today() });
export const notes = field("notes", "Catatan", { kind: "textarea" });

export function pick(name: string, label: string, options: Option[], value?: string, required = true): Field {
  return field(name, label, { kind: "select", options, required, value });
}

export function month(name: string, label: string, value = today().slice(0, 7)): Field {
  return field(name, label, { render: () => <label className="form-field"><span>{label} *</span>
    <MonthInput name={name} aria-label={label} required defaultValue={value} />
  </label> });
}

export function decimal(raw: unknown, label: string, scale = 6, optional = false): string {
  const value = String(raw ?? "").trim();
  if (!value && optional) return "";
  const parsed = parseIdrQty(value, scale);
  if (parsed === null || parsed.split(".")[0].length > 20 - scale) {
    throw new Error(`${label} harus berupa angka positif atau nol, dengan maksimal ${scale} angka di belakang koma.`);
  }
  return parsed;
}

export function amountField(name: string, label: string, value = "", required = true): Field {
  return field(name, label, { required, render: () => <label className="form-field"><span>{label}{required && " *"}</span>
    <input name={name} inputMode="decimal" required={required} defaultValue={formatDecimal(value)} onChange={(event) => groupTyping(event.currentTarget, event.nativeEvent)} />
  </label> });
}

export function arrayTable(title: string, key: string, columns: Pair[]): Pair {
  return { key, label: title, render: (row) => <RowsTable title={title} rows={childrenOf(row, key)} columns={columns} /> };
}

export function RowsTable({ title, rows, columns }: { title: string; rows: Row[]; columns: Pair[] }) {
  if (!rows.length) return <span className="muted">Belum ada data.</span>;
  return <DataTable<Row> title={title} rows={rows.map((row, index) => ({ ...row, id: row.id || `row-${index}` }))}
    columns={columns.map((column) => ({ ...column, render: column.render ?? ((row) => display(row[column.key])) }))} />;
}

type InputRow = Record<string, string>;
type EntryColumn = {
  name: string;
  label: string;
  required?: boolean;
  kind?: "decimal" | "date" | "month";
  options?: (Option & { defaults?: InputRow })[];
};

type RowDefaults = InputRow | ((rows: InputRow[]) => InputRow);

function RepeatFields({ name, label, columns, initial, minimum, maximum, defaults }: {
  name: string; label: string; columns: EntryColumn[]; initial: InputRow[]; minimum: number; maximum?: number; defaults: RowDefaults;
}) {
  const [rows, setRows] = useState(() => {
    const values = [...initial];
    while (values.length < minimum) values.push(typeof defaults === "function" ? defaults(values) : defaults);
    return values.map((value, index) => ({ key: index, value }));
  });
  const [nextKey, setNextKey] = useState(rows.length);
  return <fieldset className="form-field">
    <legend>{label}</legend>
    <input type="hidden" name={name} value={JSON.stringify(rows.map(({ value }) => value))} />
    {rows.map(({ key, value }, index) => <div className="line-grid-wrap" key={key}>
      <div className="form-fields">
        {columns.map((column) => {
          const { name, label, required, kind, options } = column;
          const current = value[name] ?? "";
          const onChange = (event: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => {
            if (kind === "decimal" && event.currentTarget instanceof HTMLInputElement) groupTyping(event.currentTarget, event.nativeEvent);
            const next = event.target.value;
            const changes = options?.find((option) => option.value === next)?.defaults;
            setRows((old) => old.map((row) => row.key === key ? { key, value: { ...row.value, ...changes, [name]: next } } : row));
          };
          return <label className="form-field" key={name}>
            <span>{label}{required && " *"}</span>
            {options ? <Select value={current} onChange={onChange} aria-label={label} required={required}>
              <option value="">Pilih {label.toLowerCase()}</option>
              {options.map((option) =>
                <option key={option.value} value={option.value}>{option.label}</option>)}
            </Select> : kind === "date" ? <DateInput aria-label={label} value={current} onChange={onChange} required={required} />
              : kind === "month" ? <MonthInput aria-label={label} value={current} onChange={onChange} required={required} />
              : <input value={current} onChange={onChange} inputMode={kind === "decimal" ? "decimal" : undefined} required={required} />}
          </label>;
        })}
        <div><button type="button" className="button" disabled={rows.length <= minimum}
          aria-label={`Hapus baris ${index + 1} dari ${label.toLowerCase()}`}
          onClick={() => setRows((old) => old.filter((row) => row.key !== key))}><Trash2 /> Hapus baris</button></div>
      </div>
    </div>)}
    <div><button type="button" className="button" disabled={maximum !== undefined && rows.length >= maximum} onClick={() => {
      setRows((old) => [...old, { key: nextKey, value: typeof defaults === "function" ? defaults(old.map((row) => row.value)) : defaults }]);
      setNextKey(nextKey + 1);
    }}><Plus /> Tambah baris {label.toLowerCase()}</button></div>
  </fieldset>;
}

export function repeating(name: string, label: string, columns: EntryColumn[], config: {
  initial?: InputRow[]; minimum?: number; maximum?: number; defaults?: RowDefaults;
} = {}): Field {
  return field(name, label, { render: () => <RepeatFields name={name} label={label} columns={columns}
    initial={config.initial ?? []} minimum={config.minimum ?? 0} maximum={config.maximum} defaults={config.defaults ?? {}} /> });
}

export function entries(raw: unknown): InputRow[] {
  return JSON.parse(String(raw || "[]")) as InputRow[];
}

export function ProductionList({ path, config }: { path: string; config: ListConfig }) {
  const { branches } = useSession();
  const screen = productionScreens.find((item) => item.path === path)!;
  return <ResourceList screen={screen} config={{ ...config, paged: true, wideDetail: true, filters: [
    { key: "branchId", label: "Cabang", options: picks(branches) }, ...(config.filters ?? []),
  ] }} />;
}
