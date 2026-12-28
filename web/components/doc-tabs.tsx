"use client";

import { useState, type ReactNode } from "react";
import { showDate } from "@/lib/business-date";
import { formatDecimal } from "@/lib/decimal";
import { DateInput } from "./date-input";
import type { Field } from "./document-form";
import { Select } from "./select";

type Values = Record<string, string>;

const terms = /term|syarat/i;
const extra = new Set([
  "note", "notes", "reason", "memo", "overrideReason", "overrideCreditReason", "overrideDiscountReason",
  "overridePriceReason", "billingAddressId", "shippingAddressId", "salespersonId", "salesUserId", "salesId",
]);

function tabOf(field: Field) {
  if (field.required) return "main";
  if (terms.test(field.name)) return "terms";
  return extra.has(field.name) ? "extra" : "main";
}

/** Isian kepala dokumen bertab; children (tabel baris) tampil di tab Rincian. */
export function DocTabs({ fields, values, onChange, decimal, children, readOnly, lockedFields = [] }: {
  fields: Field[];
  readOnly?: boolean;
  lockedFields?: string[];
  values: Values;
  onChange: (next: Values) => void;
  decimal: (value: string, set: (next: string) => void, label: string) => ReactNode;
  children?: ReactNode;
}) {
  const [tab, setTab] = useState("main");
  const tabs = [["main", "Rincian"], ["terms", "Syarat"], ["extra", "Info lain"]]
    .filter(([key]) => key === "main" || fields.some((field) => tabOf(field) === key));

  function input(field: Field) {
    const value = values[field.name] ?? "";
    if (readOnly) {
      const label = field.kind === "select" ? field.options?.find((option) => option.value === value)?.label
        : field.kind === "check" ? (value === "true" ? "Ya" : "Tidak")
          : field.kind === "decimal" ? formatDecimal(value) : field.kind === "date" ? showDate(value) : value;
      return <div key={field.name} className="form-field"><span>{field.label}</span><div>{label || "—"}</div></div>;
    }
    const set = (next: string) => onChange({ ...values, [field.name]: next });
    if (field.kind === "check") return <label key={field.name} className="form-field form-check">
      <input type="checkbox" checked={value === "true"} onChange={(event) => set(event.target.checked ? "true" : "false")} />
      <span>{field.label}</span>
      {field.hint && !readOnly && <span className="form-note">{field.hint}</span>}
    </label>;
    return <label key={field.name} className={`form-field ${field.kind === "textarea" ? "wide" : ""}`}>
      <span>{field.label}{field.required ? " *" : ""}</span>
      {field.kind === "textarea" ? <textarea value={value} onChange={(event) => set(event.target.value)} rows={3} />
        : field.kind === "select" ? <Select value={value} disabled={lockedFields.includes(field.name)} onChange={(event) => set(event.target.value)}>
          <option value="">Pilih {field.label.toLocaleLowerCase("id")}</option>
          {(field.options ?? []).map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </Select>
          : field.kind === "decimal" ? decimal(value, set, field.label)
            : field.kind === "date" ? <DateInput value={value} onChange={(event) => set(event.target.value)} />
              : <input value={value} onChange={(event) => set(event.target.value)} />}
    </label>;
  }

  return <>
    {/* Mode baca sudah berada di bawah tab halaman rincian, jadi semua bagian ditumpuk tanpa baris tab kedua. */}
    {!readOnly && tabs.length > 1 && <div className="tabs doc-tabs" role="tablist">
      {tabs.map(([key, label]) => <button key={key} type="button" role="tab" aria-selected={tab === key} onClick={() => setTab(key)}>{label}</button>)}
    </div>}
    {tabs.map(([key]) => <div key={key} hidden={!readOnly && tab !== key}>
      {fields.some((field) => tabOf(field) === key) && <details className="detail-section" open>
        <summary>{key === "main" ? "Informasi dokumen" : tabs.find(([value]) => value === key)?.[1]}</summary>
        <div className="form-fields">{fields.filter((field) => tabOf(field) === key).map(input)}</div>
      </details>}
      {key === "main" && children}
    </div>)}
  </>;
}
