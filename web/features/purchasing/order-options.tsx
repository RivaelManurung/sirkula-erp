"use client";

import { useEffect, useRef, useState } from "react";
import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { api, apiAll } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { formatDecimal } from "@/lib/decimal";
import type { ScheduleLine } from "@/lib/purchasing";

type QuoteLine = {
  sourceQuoteLineId: string; itemId: string; uomId: string; qty: string; unitPrice: string;
  warehouseId: string | null; notes: string | null;
};
export type OrderQuote = { quoteId: string; branchId: string; vendorId: string; lines: QuoteLine[] };
type Rfq = { id: string; number?: string; branchId: string; docDate: string; status: string };
type Quote = { id: string; vendorName?: string; quoteDate: string; totalAmount: string };

export function OrderQuotePicker({ branchId, onImport }: { branchId: string; onImport: (quote: OrderQuote) => void }) {
  const [rfqs, setRfqs] = useState<Rfq[]>();
  const [rfqId, setRfqId] = useState("");
  const [quotes, setQuotes] = useState<Quote[]>();
  const [quoteId, setQuoteId] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const importRequest = useRef<AbortController>(null);
  useEffect(() => () => importRequest.current?.abort(), []);
  useEffect(() => {
    const controller = new AbortController();
    apiAll<Rfq>("/rfqs?branchId=" + encodeURIComponent(branchId), { signal: controller.signal })
      .then(({ data }) => setRfqs(data.filter((rfq) => rfq.branchId === branchId && rfq.status !== "cancelled")))
      .catch((failure: Error) => { if (!controller.signal.aborted) setError(failure.message); });
    return () => controller.abort();
  }, [branchId]);

  useEffect(() => {
    if (!rfqId) return;
    const controller = new AbortController();
    api<{ data: { quotes: Quote[] } }>("/rfqs/" + encodeURIComponent(rfqId), { signal: controller.signal })
      .then(({ data }) => setQuotes(data.quotes ?? []))
      .catch((failure: Error) => { if (!controller.signal.aborted) setError(failure.message); });
    return () => controller.abort();
  }, [rfqId]);

  async function importQuote() {
    const controller = new AbortController();
    importRequest.current = controller;
    setBusy(true);
    setError("");
    try {
      const { data } = await api<{ data: OrderQuote }>("/purchase-orders/quote-lines/" + encodeURIComponent(quoteId), { signal: controller.signal });
      if (controller.signal.aborted) return;
      if (data.branchId !== branchId || !data.lines.length) throw new Error("Penawaran tidak memiliki baris yang dapat diambil untuk cabang ini.");
      onImport(data);
    } catch (failure) { if (!controller.signal.aborted) setError((failure as Error).message); }
    finally { if (!controller.signal.aborted) setBusy(false); }
  }

  return <div className="form-fields">
    {error && <p className="wide form-message" role="alert">{error}</p>}
    <label className="form-field">Permintaan penawaran
      <Select value={rfqId} disabled={busy || !rfqs?.length} onChange={(event) => {
        setRfqId(event.target.value); setQuotes(undefined); setQuoteId(""); setError("");
      }}>
        <option value="">{!rfqs ? "Memuat permintaan…" : rfqs.length ? "Pilih permintaan" : "Belum ada permintaan di cabang ini"}</option>
        {(rfqs ?? []).map((rfq) => <option key={rfq.id} value={rfq.id}>{rfq.number || "Belum bernomor"} · {showDate(rfq.docDate)}</option>)}
      </Select>
    </label>
    {rfqId && <label className="form-field">Penawaran pemasok
      <Select value={quoteId} disabled={busy || !quotes?.length} onChange={(event) => setQuoteId(event.target.value)}>
        <option value="">{!quotes ? "Memuat penawaran…" : quotes.length ? "Pilih penawaran" : "Belum ada penawaran"}</option>
        {(quotes ?? []).map((quote) => <option key={quote.id} value={quote.id}>{quote.vendorName || "Pemasok"} · {showDate(quote.quoteDate)} · {formatDecimal(quote.totalAmount)}</option>)}
      </Select>
    </label>}
    <div className="wide"><button type="button" className="button" disabled={!quoteId || busy} onClick={() => void importQuote()}>
      {busy ? "Mengambil baris…" : "Gunakan penawaran"}
    </button></div>
  </div>;
}

export const orderAddresses = [
  ["vendorAddressSnapshot", "Alamat pemasok"], ["vendorContactSnapshot", "Narahubung pemasok"],
  ["shippingAddressSnapshot", "Alamat kirim"], ["billingAddressSnapshot", "Alamat tagih"],
] as const;

export function OrderSchedule({ lines, onChange }: { lines: ScheduleLine[]; onChange: (next: ScheduleLine[]) => void }) {
  function change(index: number, patch: Partial<ScheduleLine>) {
    onChange(lines.map((line, at) => at === index ? { ...line, ...patch } : line));
  }
  return <>
    <p className="muted">{lines.length ? "Total porsi harus 100%. Nilai tiap baris dihitung saat disimpan." : "Jadwal kosong mengikuti termin pembayaran yang dipilih."}</p>
    {lines.length > 0 && <div className="table-wrap">
      <table className="mini-table">
        <thead><tr><th>Jatuh tempo</th><th>Porsi (%)</th><th>Keterangan</th><th /></tr></thead>
        <tbody>{lines.map((line, index) => <tr key={index}>
          <td><DateInput aria-label={"Jatuh tempo baris " + (index + 1)} value={line.dueDate} onChange={(event) => change(index, { dueDate: event.target.value })} /></td>
          <td><input aria-label={"Porsi baris " + (index + 1)} inputMode="decimal" value={line.portionPercent} onChange={(event) => change(index, { portionPercent: event.target.value })} /></td>
          <td><input aria-label={"Keterangan baris " + (index + 1)} value={line.description} onChange={(event) => change(index, { description: event.target.value })} /></td>
          <td><button type="button" className="button" onClick={() => onChange(lines.filter((_, at) => at !== index))}>Hapus</button></td>
        </tr>)}</tbody>
      </table>
    </div>}
    <div className="inline-actions">
      <button type="button" className="button" onClick={() => onChange([...lines, { dueDate: "", portionPercent: "", description: "" }])}>Tambah jadwal</button>
      {lines.length > 0 && <button type="button" className="button" onClick={() => onChange([])}>Ikuti termin</button>}
    </div>
  </>;
}
