"use client";

import { useEffect, useRef, useState } from "react";
import { DateInput } from "./date-input";
import { parseIdrAmount, formatDecimal, compareDecimal } from "@/lib/decimal";
import { Select } from "@/components/select";
import type { ListField, ListRule } from "@/lib/list-filters";

const limit = 4;

/**
 * Kolom yang layak jadi saringan cepat, menyisakan tempat untuk saringan bawaan halaman.
 * Tanggal tetap lewat menu Filter karena butuh rentang; kalau sudah ada kotak cari, teks kode/nama dilewati.
 */
export function quickFields(fields: ListField[], taken: string[]) {
  // Kotak cari bawaan sudah mencari kode/nomor/nama, dan pilihan cabang sudah mewakili kolom cabang.
  const searched = taken.includes("q") ? ["sku", "code", "name", "number", "docNumber", "docNo", "vendorBillNo"] : [];
  const branch = taken.includes("branchId") ? ["branchName", "branchCode", "branch"] : [];
  return fields.filter((field) => ![...taken, ...searched, ...branch].includes(field.key))
    .sort((a, b) => Number(a.kind === "number") - Number(b.kind === "number"))
    .slice(0, Math.max(0, limit - taken.length));
}

function QuickInput({ field, value, onCommit }: { field: ListField; value: string; onCommit: (value: string) => void }) {
  const [draft, setDraft] = useState(value);
  const commit = useRef(onCommit);
  useEffect(() => { commit.current = onCommit; });
  // Nilai dari URL (tautan, Hapus filter) menimpa ketikan; spasi yang sedang diketik dibiarkan.
  useEffect(() => { setDraft((current) => current.trim() === value ? current : value); }, [value]);
  useEffect(() => {
    if (draft.trim() === value) return;
    const timer = window.setTimeout(() => commit.current(draft.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [draft, value]);
  return <input className="quick-filter" aria-label={field.label} placeholder={field.label} value={draft}
    inputMode={field.kind === "number" ? "decimal" : undefined} onChange={(event) => setDraft(event.target.value)} />;
}

export function QuickFilters({ fields, rules, onRules }: { fields: ListField[]; rules: ListRule[]; onRules: (rules: ListRule[]) => void }) {
  return <>{fields.map((field) => {
    const options = field.options ?? (field.kind === "boolean" ? [{ value: "true", label: "Ya" }, { value: "false", label: "Tidak" }] : undefined);
    const op: ListRule["op"] = options || field.kind ? "eq" : "contains";
    const value = rules.find((rule) => rule.field === field.key && rule.op === op)?.value ?? "";
    const set = (next: string) => onRules([...rules.filter((rule) => rule.field !== field.key), ...(next ? [{ field: field.key, op, value: next }] : [])]);
    if (!options && field.kind === "date") return <div className="quick-filter" key={field.key}>
      <DateInput aria-label={field.label} placeholder={field.label} value={value} onChange={(event) => set(event.target.value)} />
    </div>;
    if (!options && field.kind === "number") return <QuickRange key={field.key} field={field}
      rule={rules.find((rule) => rule.field === field.key && rule.op === "between")}
      onCommit={(range) => onRules([...rules.filter((rule) => rule.field !== field.key), ...range])} />;
    if (!options) return <QuickInput key={field.key} field={field} value={value} onCommit={set} />;
    return <div className="quick-filter" key={field.key}>
      <Select aria-label={field.label} value={value} onChange={(event) => set(event.target.value)}>
        <option value="">{field.label}</option>
        {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
      </Select>
    </div>;
  })}</>;
}

function QuickRange({ field, rule, onCommit }: { field: ListField; rule?: ListRule; onCommit: (range: ListRule[]) => void }) {
  const from = rule?.value ?? "";
  const to = rule?.valueTo ?? "";
  const [minimum, setMinimum] = useState(from ? formatDecimal(from) : "");
  const [maximum, setMaximum] = useState(to ? formatDecimal(to) : "");
  useEffect(() => { setMinimum(from ? formatDecimal(from) : ""); setMaximum(to ? formatDecimal(to) : ""); }, [from, to]);
  function apply() {
    if (!minimum.trim() && !maximum.trim()) { if (rule) onCommit([]); return; }
    const low = parseIdrAmount(minimum);
    const high = parseIdrAmount(maximum);
    if (low && high && compareDecimal(low, high) <= 0 && (low !== from || high !== to)) {
      onCommit([{ field: field.key, op: "between", value: low, valueTo: high }]);
    }
  }
  return <div className="quick-filter quick-range" role="group" aria-label={`Rentang ${field.label}`}>
    <input inputMode="decimal" aria-label={`Minimum ${field.label}`} placeholder={`Min. ${field.label}`}
      value={minimum} onChange={(event) => setMinimum(event.target.value)} onBlur={apply} onKeyDown={(event) => { if (event.key === "Enter") apply(); }} />
    <input inputMode="decimal" aria-label={`Maksimum ${field.label}`} placeholder={`Maks. ${field.label}`}
      value={maximum} onChange={(event) => setMaximum(event.target.value)} onBlur={apply} onKeyDown={(event) => { if (event.key === "Enter") apply(); }} />
  </div>;
}
