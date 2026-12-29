"use client";

import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { DocumentForm } from "@/components/document-form";
import { Select } from "@/components/select";
import { parseIdrAmount, parseIdrQty } from "@/lib/decimal";
import { localToday, post, useList, type Opportunity } from "./shared";

type Item = { id: string; name: string; baseUomId: string };
type Line = { key: number; itemId: string; qty: string; price: string };

/** Penawaran dari peluang: pelanggan, cabang, dan sales sudah diketahui; hanya barang yang diisi. */
export function QuoteForm({ opportunity, onClose, onSaved }: { opportunity: Opportunity; onClose: () => void; onSaved: () => void }) {
  const { rows: items = [] } = useList<Item>("/items?limit=200");
  const [lines, setLines] = useState<Line[]>([{ key: 1, itemId: "", qty: "1", price: "" }]);
  const patch = (key: number, part: Partial<Line>) => setLines((all) => all.map((l) => l.key === key ? { ...l, ...part } : l));

  return <DocumentForm
    title="Buat penawaran"
    description={`${opportunity.subjectName} · ${opportunity.title}`}
    submitLabel="Simpan draf penawaran"
    fields={[
      { name: "docDate", label: "Tanggal", kind: "date", required: true, value: localToday() },
      { name: "validUntil", label: "Berlaku sampai", kind: "date" },
      { name: "lines", label: "Barang", render: () => <div role="group" aria-label="Barang">
        {lines.map((line, index) => <div key={line.key} style={{ display: "flex", gap: 8, marginBottom: 8, alignItems: "center" }}>
          <Select aria-label={`Barang baris ${index + 1}`} value={line.itemId} onChange={(e) => patch(line.key, { itemId: e.target.value })}>
            <option value="">Pilih barang</option>
            {items.map((i) => <option key={i.id} value={i.id}>{i.name}</option>)}
          </Select>
          <input aria-label={`Kuantitas baris ${index + 1}`} placeholder="Jumlah" inputMode="decimal" value={line.qty} onChange={(e) => patch(line.key, { qty: e.target.value })} />
          <input aria-label={`Harga satuan baris ${index + 1}`} placeholder="Harga satuan" inputMode="decimal" value={line.price} onChange={(e) => patch(line.key, { price: e.target.value })} />
          <button type="button" className="button icon-button" aria-label="Hapus baris" disabled={lines.length === 1} onClick={() => setLines((all) => all.filter((l) => l.key !== line.key))}><Trash2 size={14} /></button>
        </div>)}
        <button type="button" className="button" onClick={() => setLines((all) => [...all, { key: Date.now(), itemId: "", qty: "1", price: "" }])}><Plus size={14} /> Tambah baris</button>
      </div> },
    ]}
    onClose={onClose}
    onSave={async ({ lines: _ignored, ...values }) => {
      const payload = lines.map((l) => {
        const qty = parseIdrQty(l.qty, 6);
        const unitPrice = parseIdrAmount(l.price);
        const item = items.find((i) => i.id === l.itemId);
        if (!item || qty === null || unitPrice === null) throw new Error("Setiap baris wajib berisi barang, kuantitas, dan harga yang valid.");
        return { itemId: item.id, uomId: item.baseUomId, qty, unitPrice };
      });
      await post(`/crm/opportunities/${encodeURIComponent(opportunity.id)}/quotation`, { ...values, lines: payload });
      onSaved();
    }}
  />;
}
