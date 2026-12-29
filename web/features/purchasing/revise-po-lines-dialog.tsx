"use client";

import { useState } from "react";
import { api } from "@/lib/api";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { DecimalInput } from "./decimal-input";
import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { buildRevisePOLinesPayload, isPOLineLockedForPrice } from "@/lib/purchasing";
import type { Row } from "./model";
import { Dialog } from "@/components/dialog";

export function RevisePOLinesDialog({ doc, lines, warehouses, onClose, onSaved }: {
  doc: Row;
  lines: Row[];
  warehouses: { value: string; label: string }[];
  onClose: () => void;
  onSaved: (updated: Row) => void;
}) {
  const first = lines[0];
  const [lineId, setLineId] = useState(String(first?.id ?? ""));
  const [qty, setQty] = useState(String(first?.qty ?? ""));
  const [unitPrice, setUnitPrice] = useState(String(first?.unitPrice ?? ""));
  const [warehouseId, setWarehouseId] = useState(String(first?.warehouseId ?? ""));
  const [neededDate, setNeededDate] = useState(String(first?.neededDate ?? ""));
  const [description, setDescription] = useState(String(first?.description ?? ""));
  const [notes, setNotes] = useState(String(first?.notes ?? ""));
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const selected = lines.find((l) => String(l.id) === lineId);
  const priceLocked = selected ? isPOLineLockedForPrice(selected) : false;

  function selectLine(nextId: string) {
    setLineId(nextId);
    const target = lines.find((l) => String(l.id) === nextId);
    setQty(String(target?.qty ?? ""));
    setUnitPrice(String(target?.unitPrice ?? ""));
    setWarehouseId(String(target?.warehouseId ?? ""));
    setNeededDate(String(target?.neededDate ?? ""));
    setDescription(String(target?.description ?? ""));
    setNotes(String(target?.notes ?? ""));
    setError("");
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!lineId || !qty.trim()) { setError("Pilih baris PO dan isi jumlah baru."); return; }
    if (!priceLocked && !unitPrice.trim()) { setError("Harga satuan baru wajib diisi."); return; }
    if (!reason.trim()) { setError("Alasan revisi wajib diisi."); return; }
    setBusy(true); setError("");
    try {
      const revised = buildRevisePOLinesPayload(lines, lineId, {
        qty: qty.trim(),
        unitPrice: unitPrice.trim(),
        warehouseId,
        neededDate,
        description,
        notes,
      });
      const { data } = await api<{ data: Row }>(`/purchase-orders/${encodeURIComponent(String(doc.id))}/revise-lines`, {
        method: "POST",
        body: JSON.stringify({ version: Number(doc.version ?? 1), reason: reason.trim(), lines: revised }),
      });
      onSaved(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Gagal menyimpan revisi baris PO.");
      setBusy(false);
    }
  }

  return <Dialog title="Revisi baris PO" description="Jumlah tidak boleh di bawah jumlah yang diterima atau ditagih. Jika melewati ambang, persetujuan diulang." onClose={onClose} busy={busy}>
    <form onSubmit={(e) => void submit(e)}>
      <div className="form-fields">
        {error && <div className="form-message wide" role="alert">{error}</div>}
        <label className="form-field wide"><span>Baris PO *</span>
          <Select value={lineId} onChange={(e) => selectLine(e.target.value)}>
            {lines.map((l, i) => <option key={String(l.id)} value={String(l.id)}>{i + 1}. {String(l.itemName ?? "Barang")} ({formatQty(String(l.qty ?? "0"))})</option>)}
          </Select>
        </label>
        <label className="form-field"><span>Jumlah baru *</span>
          <DecimalInput value={qty} qty label="Jumlah baru" onChange={setQty} />
        </label>
        <div className="form-field"><span>Harga satuan baru{priceLocked ? "" : " *"}</span>
          {priceLocked ? <>
            <input value={formatDecimal(unitPrice)} disabled aria-label="Harga satuan baru" />
            <span className="form-note">Harga terkunci karena baris sudah diterima atau ditagih.</span>
          </> : <DecimalInput value={unitPrice} label="Harga satuan baru" onChange={setUnitPrice} />}
        </div>
        <label className="form-field"><span>Gudang baris</span>
          <Select value={warehouseId} onChange={(e) => setWarehouseId(e.target.value)}>
            <option value="">Ikuti gudang dokumen</option>
            {warehouses.map((w) => <option key={w.value} value={w.value}>{w.label}</option>)}
          </Select>
        </label>
        <label className="form-field"><span>Tanggal dibutuhkan</span>
          <DateInput aria-label="Tanggal dibutuhkan" value={neededDate} onChange={(e) => setNeededDate(e.target.value)} />
        </label>
        <label className="form-field wide"><span>Deskripsi</span>
          <input aria-label="Deskripsi" value={description} onChange={(e) => setDescription(e.target.value)} />
        </label>
        <label className="form-field wide"><span>Catatan baris</span>
          <input aria-label="Catatan baris" value={notes} onChange={(e) => setNotes(e.target.value)} />
        </label>
        <label className="form-field wide"><span>Alasan *</span>
          <textarea aria-label="Alasan" required rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
        </label>
      </div>
      <footer className="form-footer">
        <button type="button" className="button outline" disabled={busy} onClick={onClose}>Batal</button>
        <button type="submit" className="button primary" disabled={busy}>{busy ? "Memproses…" : "Simpan revisi"}</button>
      </footer>
    </form>
  </Dialog>;
}
