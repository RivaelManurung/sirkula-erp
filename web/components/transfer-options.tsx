import { useState } from "react";
import { Select } from "./select";
import type { FileFormat, TransferColumn } from "@/lib/data-transfer";

export function FileFormatInput({ value, onChange }: { value: FileFormat; onChange: (value: FileFormat) => void }) {
  return <label className="form-field">
    <span>Format berkas</span>
    <Select value={value} onChange={(event) => onChange(event.target.value === "xlsx" ? "xlsx" : "csv")}>
      <option value="csv">CSV</option>
      <option value="xlsx">Excel (.xlsx)</option>
    </Select>
  </label>;
}

export function TransferColumns({ columns, selected, onChange }: {
  columns: TransferColumn[];
  selected: string[];
  onChange: (selected: string[]) => void;
}) {
  const [search, setSearch] = useState("");
  const matching = columns.filter(({ key, label }) => `${label} ${key}`.toLocaleLowerCase("id").includes(search.trim().toLocaleLowerCase("id")));
  return <fieldset className="wide transfer-columns">
    <legend>Kolom ({selected.length} dipilih)</legend>
    <div className="inline-actions">
      <button type="button" className="button" onClick={() => onChange(columns.map((column) => column.key))}>Pilih semua</button>
      <button type="button" className="button" onClick={() => onChange(columns.filter((column) => column.required).map((column) => column.key))}>Hanya wajib</button>
      <button type="button" className="button" onClick={() => onChange([])}>Kosongkan</button>
    </div>
    <input type="search" aria-label="Cari kolom" placeholder="Cari kolom" value={search} onChange={(event) => setSearch(event.target.value)} />
    <div className="transfer-column-list">
      {matching.map(({ key, label, required }) => <label key={key}>
        <input type="checkbox" checked={selected.includes(key)} onChange={(event) => onChange(
          event.target.checked ? [...selected, key] : selected.filter((value) => value !== key),
        )} />
        {label}{required && <span className="muted"> (wajib)</span>}
      </label>)}
      {!matching.length && <span className="muted">Tidak ada kolom yang cocok.</span>}
    </div>
  </fieldset>;
}
