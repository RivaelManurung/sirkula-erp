"use client";

import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import type { Option } from "@/components/filter-bar";
import { Select } from "@/components/select";
import { DecimalInput } from "./decimal-input";
import { pickItem } from "./payload";

export type PriceItemRow = Record<string, string>;
export type PriceItemOption = { value: string; label: string; baseUomId: string };

/** Baris barang dan harga sebuah daftar harga; disimpan dengan mengganti seluruh baris. */
export function PriceItemsEditor({ initial, items, uoms, onChange }: {
  initial: PriceItemRow[];
  items: PriceItemOption[];
  uoms: Option[];
  onChange: (rows: PriceItemRow[]) => void;
}) {
  const [rows, setRows] = useState(() => (initial.length ? initial : [{}] as PriceItemRow[]).map((row, key) => ({ key, row })));
  const [nextKey, setNextKey] = useState(rows.length);
  function change(next: typeof rows) {
    setRows(next);
    onChange(next.map((entry) => entry.row));
  }
  const update = (key: number, edit: (row: PriceItemRow) => PriceItemRow) =>
    change(rows.map((entry) => (entry.key === key ? { key, row: edit(entry.row) } : entry)));

  return (
    <div role="group" aria-label="Barang dan harga">
      <div className="table-wrap">
        <table className="data-table">
          <thead>
            <tr><th style={{ minWidth: 260 }}>Barang</th><th style={{ minWidth: 130 }}>Satuan</th><th>Jumlah minimum</th><th>Harga</th><th /></tr>
          </thead>
          <tbody>
            {rows.map(({ key, row }) => (
              <tr key={key}>
                <td>
                  <Select aria-label="Barang" value={row.itemId ?? ""} onChange={(e) => {
                    const itemId = e.target.value;
                    update(key, (r) => pickItem(r, itemId, items.find((item) => item.value === itemId)?.baseUomId ?? ""));
                  }}>
                    <option value="">Pilih barang</option>
                    {items.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
                  </Select>
                </td>
                <td>
                  <Select aria-label="Satuan" value={row.uomId ?? ""} onChange={(e) => { const uomId = e.target.value; update(key, (r) => ({ ...r, uomId })); }}>
                    <option value="">Satuan</option>
                    {uoms.map((uom) => <option key={uom.value} value={uom.value}>{uom.label}</option>)}
                  </Select>
                </td>
                <td className="numeric">
                  <DecimalInput qty label="Jumlah minimum" value={row.minQty ?? ""} onChange={(minQty) => update(key, (r) => ({ ...r, minQty }))} />
                </td>
                <td className="numeric">
                  <DecimalInput label="Harga" value={row.unitPrice ?? ""} onChange={(unitPrice) => update(key, (r) => ({ ...r, unitPrice }))} />
                </td>
                <td>
                  <button type="button" className="icon-button" aria-label="Hapus baris" onClick={() => change(rows.filter((entry) => entry.key !== key))}>
                    <Trash2 size={14} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <button type="button" className="button" onClick={() => { change([...rows, { key: nextKey, row: {} }]); setNextKey(nextKey + 1); }}>
        <Plus size={14} /> Tambah barang
      </button>
    </div>
  );
}
