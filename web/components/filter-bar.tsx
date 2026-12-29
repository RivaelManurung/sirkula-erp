"use client";

import { useEffect, useRef, useState } from "react";
import { ArrowDownNarrowWide, ArrowDownUp, ArrowDownWideNarrow, ListFilter, X } from "lucide-react";
import { QuickFilters, quickFields } from "./quick-filters";
import { Select } from "@/components/select";
import { MonthInput } from "./month-input";
import { DateInput } from "@/components/date-input";

import { operatorLabels, operators, parseRules, type ListField, type ListRule } from "@/lib/list-filters";

export type Option = { value: string; label: string };
/** `server`: nilainya dikirim sebagai query ke API, bukan disaring di peramban. */
export type Filter = { key: string; label: string; options?: Option[]; advanced?: boolean; server?: boolean; month?: boolean; hidden?: boolean };

export function FilterBar({ filters, values, onChange, onClear, sort, onSort, ruleFields, rules = [], onRules, sortFields, sortBy, onColumnSort }: {
  filters: Filter[]; values: Record<string, string>; onChange: (key: string, value: string) => void;
  ruleFields?: ListField[]; rules?: ListRule[]; onRules?: (rules: ListRule[]) => void;
  sortFields?: ListField[]; sortBy?: string; onColumnSort?: (field: string, direction: string) => void;
  onClear: () => void; sort?: string; onSort?: (value: string) => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const filterMenu = useRef<HTMLDetailsElement>(null);
  const [draft, setDraft] = useState<ListRule[]>([]);
  const count = filters.filter((filter) => values[filter.key]).length + rules.length;
  const valid = ruleFields ? parseRules(JSON.stringify(draft), ruleFields) : [];
  function changeRule(index: number, next: ListRule) {
    setDraft((current) => current.map((rule, i) => i === index ? next : rule));
  }
  useEffect(() => {
    function keyboard(event: KeyboardEvent) {
      if (event.key === "/" && !document.querySelector("dialog[open]") &&
          !(event.target instanceof Element && event.target.closest("input, textarea, select, [contenteditable]"))) {
        const input = root.current?.querySelector<HTMLInputElement>("input");
        if (input) { event.preventDefault(); input.focus(); }
      }
    }
    window.addEventListener("keydown", keyboard);
    return () => window.removeEventListener("keydown", keyboard);
  }, []);

  function field({ key, label, options, advanced, month }: Filter) {
    return <label key={key} className="filter-field">
      {advanced && <span>{label}</span>}
      {month ? <MonthInput allowEmpty aria-label={label} value={values[key] ?? ""} onChange={(event) => onChange(key, event.target.value)} />
        : options ? <Select aria-label={label} value={values[key] ?? ""} onChange={(event) => onChange(key, event.target.value)}>
        <option value="">{label}</option>
        {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
      </Select> : /date$|^(validUntil|effectiveFrom|effectiveTo|startsOn|endsOn)$/i.test(key) ? <DateInput aria-label={label.replace(/ \(YYYY-MM-DD\)/, "")} value={values[key] ?? ""} onChange={(event) => onChange(key, event.target.value)} />
        : <input aria-label={label} placeholder={label} value={values[key] ?? ""} onChange={(event) => onChange(key, event.target.value)} />}
    </label>;
  }

  return <div ref={root} className="filters" aria-label="Filter daftar" role="group">
    {filters.filter((filter) => !filter.advanced && !filter.hidden).map(field)}
    {ruleFields && onRules && <QuickFilters fields={quickFields(ruleFields, filters.filter((filter) => !filter.hidden).map((filter) => filter.key))} rules={rules} onRules={onRules} />}
    {(!!filters.length || !!ruleFields?.length) && <details className="menu" ref={filterMenu}>
      <summary className="button" onClick={() => { if (!filterMenu.current?.open) setDraft(rules); }}>
        <ListFilter /> Filter <span className="filter-count">{count}</span>
      </summary>
      <div className="popover filter-menu">
        {filters.filter((filter) => filter.advanced && !filter.hidden).map(field)}
        {ruleFields?.length ? <>
          {draft.map((rule, index) => {
            const column = ruleFields.find((entry) => entry.key === rule.field) ?? ruleFields[0];
            const options = column.options ?? (column.kind === "boolean" ? [{ value: "true", label: "Ya" }, { value: "false", label: "Tidak" }] : undefined);
            function valueInput(key: "value" | "valueTo", label: string) {
              const props = { "aria-label": label, value: rule[key] ?? "",
                onChange: (event: { target: { value: string } }) => changeRule(index, { ...rule, [key]: event.target.value }) };
              if (options) return <Select {...props}><option value="">Pilih nilai</option>{options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</Select>;
              return column.kind === "date" ? <DateInput {...props} />
                : <input {...props} placeholder={column.kind === "number" ? "Mis. 150000.50" : label} inputMode={column.kind === "number" ? "decimal" : undefined} />;
            }
            return <div className="operator-row" key={index}>
              <Select aria-label="Kolom filter" value={rule.field} onChange={(event) => changeRule(index, { field: event.target.value, op: "eq" })}>
                {ruleFields.map((entry) => <option key={entry.key} value={entry.key}>{entry.label}</option>)}
              </Select>
              <Select aria-label="Operator filter" value={rule.op} onChange={(event) => changeRule(index, { ...rule, op: event.target.value as ListRule["op"] })}>
                {operators(column).map((op) => <option key={op} value={op}>{operatorLabels[op]}</option>)}
              </Select>
              {rule.op !== "is_empty" && valueInput("value", rule.op === "between" ? "Dari" : "Nilai")}
              {rule.op === "between" && valueInput("valueTo", "Sampai")}
              <button className="button icon-button" type="button" aria-label="Hapus baris filter" onClick={() => setDraft(draft.filter((_, i) => index !== i))}><X /></button>
            </div>;
          })}
          <div className="inline-actions filter-panel-actions">
            <button type="button" disabled={draft.length >= 20} onClick={() => setDraft([...draft, { field: ruleFields[0].key, op: "eq" }])}>Tambah filter</button>
            <button type="button" onClick={() => { setDraft([]); onClear(); filterMenu.current?.removeAttribute("open"); }}>Hapus semua</button>
            <button className="button primary" type="button" disabled={valid.length !== draft.length} onClick={() => { onRules?.(valid); filterMenu.current?.removeAttribute("open"); }}>Terapkan</button>
          </div>
        </> : count > 0 && <button type="button" onClick={onClear}><X /> Hapus filter</button>}
      </div>
    </details>}
    {!!sortFields?.length && <div className="sort-control">
      <button type="button" className="button icon-button" disabled={!sortBy} aria-label={sort === "desc" ? "Urutan turun, ganti ke naik" : "Urutan naik, ganti ke turun"}
        title={sort === "desc" ? "Turun" : "Naik"} onClick={() => sortBy && onColumnSort?.(sortBy, sort === "desc" ? "asc" : "desc")}>
        {sort === "desc" ? <ArrowDownWideNarrow /> : <ArrowDownNarrowWide />}
      </button>
      <Select aria-label="Kolom urutan" value={sortBy ?? ""} onChange={(event) => onColumnSort?.(event.target.value, sort || "asc")}>
        <option value="">Urutan awal</option>
        {sortFields.map((column) => <option key={column.key} value={column.key}>{column.label}</option>)}
      </Select>
    </div>}
    {onSort && <label className="filter-field"><ArrowDownUp aria-hidden="true" /><Select aria-label="Urutkan" value={sort} onChange={(event) => onSort(event.target.value)}>
      <option value="">Urutan awal</option>
      <option value="asc">Nama atau kode ↑</option>
      <option value="desc">Nama atau kode ↓</option>
    </Select></label>}
  </div>;
}
