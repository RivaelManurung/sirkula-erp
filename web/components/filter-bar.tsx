"use client";

import { useEffect, useRef } from "react";
import { ArrowDownUp, ListFilter, X } from "lucide-react";
import { Select } from "@/components/select";
import { MonthInput } from "./month-input";
import { DateInput } from "@/components/date-input";

export type Option = { value: string; label: string };
/** `server`: nilainya dikirim sebagai query ke API, bukan disaring di peramban. */
export type Filter = { key: string; label: string; options?: Option[]; advanced?: boolean; server?: boolean; month?: boolean };

export function FilterBar({ filters, values, onChange, onClear, sort, onSort }: {
  filters: Filter[]; values: Record<string, string>; onChange: (key: string, value: string) => void;
  onClear: () => void; sort?: string; onSort?: (value: string) => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const count = filters.filter((filter) => values[filter.key]).length;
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
      </Select> : /date$/i.test(key) ? <DateInput aria-label={label.replace(/ \(YYYY-MM-DD\)/, "")} value={values[key] ?? ""} onChange={(event) => onChange(key, event.target.value)} />
        : <input aria-label={label} placeholder={label} value={values[key] ?? ""} onChange={(event) => onChange(key, event.target.value)} />}
    </label>;
  }

  return <div ref={root} className="filters" aria-label="Filter daftar" role="group">
    {filters.filter((filter) => !filter.advanced).map(field)}
    {!!filters.length && <details className="menu">
      <summary className="button"><ListFilter /> Filter <span className="filter-count">{count}</span></summary>
      <div className="popover filter-menu">
        {filters.filter((filter) => filter.advanced).map(field)}
        {filters.every((filter) => !filter.advanced) && <p className="muted">Gunakan kolom filter pada daftar.</p>}
        {count > 0 && <button type="button" onClick={onClear}><X /> Hapus filter</button>}
      </div>
    </details>}
    {onSort && <label className="filter-field"><ArrowDownUp aria-hidden="true" /><Select aria-label="Urutkan" value={sort} onChange={(event) => onSort(event.target.value)}>
      <option value="">Urutan awal</option>
      <option value="asc">Nama atau kode ↑</option>
      <option value="desc">Nama atau kode ↓</option>
    </Select></label>}
  </div>;
}
