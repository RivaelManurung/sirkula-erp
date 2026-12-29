"use client";

import Link from "next/link";
import { CircleAlert, Printer, RotateCcw, ShieldAlert, XCircle } from "lucide-react";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { showDate } from "@/lib/business-date";
import { posSaleStatusLabels } from "@/lib/distribution-labels";
import { money } from "./money";

type Rec = Record<string, unknown> & { id: string };

export function isReturn(sale: Rec) {
  return sale.isReturn === true || (sale.isReturn == null && sale.kind === "return");
}

export const receiptHref = (id: string, width: string) => `/api/pos/sales/${encodeURIComponent(id)}/receipt?width=${width}`;

type Props = {
  sales?: Rec[];
  draftsOnly: boolean;
  receiptWidth: string;
  onReceiptWidth: (value: string) => void;
  canPost: boolean;
  canCreate: boolean;
  canVoid: boolean;
  activeSessionId?: string;
  busy: boolean;
  onPost: (sale: Rec) => void;
  onDiscard: (sale: Rec) => void;
  onReturn: (sale: Rec) => void;
  onVoid: (sale: Rec) => void;
};

export function SaleHistory({ sales, draftsOnly, receiptWidth, onReceiptWidth, canPost, canCreate, canVoid, activeSessionId, busy, onPost, onDiscard, onReturn, onVoid }: Props) {
  return <section id="history">
    <div className="page-section">
      <h2>{draftsOnly ? "Draf sesi kasir" : "Riwayat Transaksi Kasir"}</h2>
      {draftsOnly && <Link href="/pos/terminal#history" className="button">Semua transaksi</Link>}
      <label className="inline-actions">Lebar struk
        <Select value={receiptWidth} onChange={(event) => onReceiptWidth(event.target.value)}>
          <option value="80mm">80 mm</option><option value="58mm">58 mm</option>
        </Select>
      </label>
    </div>
    {!sales ? <EmptyState icon={CircleAlert} title="Memuat riwayat…" />
      : sales.length === 0 ? <EmptyState icon={ShieldAlert} title={draftsOnly ? "Belum ada draf pada sesi ini" : "Belum ada transaksi POS"} />
        : <DataTable rows={sales} title="Riwayat struk POS" columns={[
          { key: "number", label: "No. struk", render: (r) => String(r.number ?? (r.status === "draft" ? "Draf" : "Draf dihapus")) },
          { key: "docDate", label: "Tanggal", render: (r) => showDate(String(r.docDate ?? r.createdAt ?? "")) },
          { key: "isReturn", label: "Jenis", render: (r) => isReturn(r) ? "Retur" : "Penjualan" },
          { key: "grandTotal", label: "Total", numeric: true, render: (r) => money(String(r.grandTotal ?? "0")) },
          { key: "status", label: "Status", render: (r) => {
            const st = posSaleStatusLabels[String(r.status ?? "draft")] ?? { label: String(r.status ?? "draft") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => (
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              {r.status !== "draft" && Boolean(r.number) && <a className="button" href={receiptHref(r.id, receiptWidth)} target="_blank" rel="noreferrer"><Printer size={13} /> Struk</a>}
              {canPost && r.status === "draft" && r.sessionId === activeSessionId &&
                <button type="button" className="button" disabled={busy} onClick={() => onPost(r)}>Posting draf</button>}
              {canCreate && r.status === "draft" &&
                <button type="button" className="button" disabled={busy} onClick={() => onDiscard(r)}>Hapus draf</button>}
              {canCreate && r.status === "posted" && !isReturn(r) &&
                <button type="button" className="button" onClick={() => onReturn(r)}><RotateCcw size={13} /> Retur</button>}
              {canVoid && r.status === "posted" && !isReturn(r) &&
                <button type="button" className="button" onClick={() => onVoid(r)}><XCircle size={13} /> Void</button>}
            </div>
          ) },
        ]} />}
  </section>;
}
