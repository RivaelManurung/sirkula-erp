"use client";

import { Children, isValidElement, useState, type ReactNode } from "react";
import { Pencil, Plus } from "lucide-react";
import { formatDecimal, sumDecimals } from "@/lib/decimal";
import { DocumentForm } from "./document-form";

export function useLineActions(count: number, add: (count: number) => void, remove: (ids: number[]) => void) {
  const [selected, setSelected] = useState<number[]>([]);
  const [editIndex, setEditIndex] = useState<number>();
  const [adding, setAdding] = useState(false);
  const picked = selected.filter((index) => index < count);
  const all = count > 0 && picked.length === count;
  return {
    clear: () => setSelected([]),
    header: <th><input type="checkbox" aria-label="Pilih semua baris" checked={all} onChange={() => setSelected(all ? [] : Array.from({ length: count }, (_, index) => index))} /></th>,
    checkbox: (index: number) => <td><input type="checkbox" aria-label={`Pilih baris ${index + 1}`}
      checked={picked.includes(index)} onChange={() => setSelected(picked.includes(index) ? picked.filter((id) => id !== index) : [...picked, index])} /></td>,
    editButton: (index: number) => <button type="button" className="button icon-button" aria-label={`Ubah baris ${index + 1}`} onClick={() => setEditIndex(index)}><Pencil /></button>,
    toolbar: <div className="inline-actions">
      <button type="button" className="button" onClick={() => add(1)}><Plus /> Tambah baris</button>
      <button type="button" className="button" onClick={() => setAdding(true)}>Tambah banyak</button>
      {!!picked.length && <button type="button" className="button" onClick={() => { remove(picked); setSelected([]); }}>Hapus {picked.length} baris terpilih</button>}
    </div>,
    dialogs: (fields: (index: number) => { label: string; input: ReactNode }[]) => <>
      {adding && <DocumentForm title="Tambah banyak baris" submitLabel="Tambah"
        fields={[{ name: "count", label: "Jumlah baris", kind: "integer", value: 5, min: 1, max: 200, required: true }]}
        onClose={() => setAdding(false)} onSave={async ({ count: amount }) => { add(amount as number); setAdding(false); }} />}
      {editIndex !== undefined && editIndex < count && <dialog className="dialog" aria-label={`Ubah baris ${editIndex + 1}`}
        ref={(node) => { if (node && !node.open) node.showModal(); }} onClose={() => setEditIndex(undefined)}>
        <header className="form-header"><h2>Baris {editIndex + 1}</h2></header>
        <div className="form-fields">{fields(editIndex).map(({ label, input }, index) => <div key={index} className="form-field">
          <span>{label}</span>{isValidElement<{ children?: ReactNode }>(input) && input.type === "td" ? Children.toArray(input.props.children) : input}
        </div>)}</div>
        <footer className="form-footer"><button type="button" className="button primary" onClick={() => setEditIndex(undefined)}>Selesai</button></footer>
      </dialog>}
    </>,
  };
}

export function LineSummary({ quantities, amounts }: { quantities?: string[]; amounts?: string[] }) {
  if (!quantities && !amounts) return null;
  return <div className="inline-actions line-summary">
    {quantities && <span>Total qty <strong>{formatDecimal(sumDecimals(quantities, 6))}</strong></span>}
    {amounts && <span>Total nilai <strong>{formatDecimal(sumDecimals(amounts))}</strong></span>}
  </div>;
}
