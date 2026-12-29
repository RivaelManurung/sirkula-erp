"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { ArrowDownUp, Lock, Printer } from "lucide-react";
import { Dialog } from "@/components/dialog";
import { confirmDialog } from "@/lib/confirm";
import { api, ApiError } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { addDecimal, compareDecimal, groupTyping, mulDecimal, parseIdrAmount, subDecimal } from "@/lib/decimal";
import { makeF5IdempotencyKey, posPaymentMethodLabels, posSessionStatusLabels } from "@/lib/distribution-labels";
import { money } from "./money";

type Rec = Record<string, unknown> & { id: string };
type Summary = {
  cashReceived: string; changeGiven: string; cashRefunds: string; cashIn: string; cashOut: string;
  nonCash: { method: string; amount: string }[];
  saleCount: number; saleTotal: string; discountTotal: string; taxTotal: string;
  returnCount: number; returnTotal: string; voidCount: number; draftCount: number;
};
type Movement = { id: string; direction: "in" | "out"; amount: string; reason: string; createdAt: string };
type Session = Rec & { summary: Summary; cashMovements?: Movement[] };

const denominations = ["100000", "50000", "20000", "10000", "5000", "2000", "1000", "500", "200", "100"];
const text = (value: unknown, fallback = "—") => value === null || value === undefined || value === "" ? fallback : String(value);
const methodLabel = (method: string) => (posPaymentMethodLabels as Record<string, string>)[method] ?? method;

type Props = {
  sessionId: string;
  closing: boolean;
  canMove: boolean;
  canClose: boolean;
  onClose: () => void;
  onMove: (session: Rec) => void;
  onStartClose: () => void;
  onClosed: () => void;
};

/** Rincian satu sesi kasir: asal angka kas seharusnya, dan hitungan fisik saat menutup. */
export function SessionDialog({ sessionId, closing, canMove, canClose, onClose, onMove, onStartClose, onClosed }: Props) {
  const [session, setSession] = useState<Session>();
  const [problem, setProblem] = useState("");
  const [counts, setCounts] = useState<Record<string, string>>({});
  const [manual, setManual] = useState("");
  const [notes, setNotes] = useState("");
  const [busy, setBusy] = useState(false);

  const [reload, setReload] = useState(0);

  async function discardDrafts() {
    if (!await confirmDialog("Hapus seluruh transaksi draf pada sesi ini? Draf belum memengaruhi stok maupun kas.", "Hapus seluruh draf")) return;
    setBusy(true);
    setProblem("");
    try {
      const drafts = await api<{ data: Rec[] }>(`/pos/sales?${new URLSearchParams({ sessionId, status: "draft" })}`);
      for (const draft of drafts.data ?? []) await api(`/pos/sales/${encodeURIComponent(draft.id)}/discard`, { method: "POST" });
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menghapus draf.");
    } finally {
      setBusy(false);
      setReload((value) => value + 1);
    }
  }

  useEffect(() => {
    api<{ data: Session }>(`/pos/sessions/${encodeURIComponent(sessionId)}`)
      .then((r) => setSession(r.data))
      .catch((e: unknown) => setProblem(e instanceof ApiError ? e.message : "Gagal memuat sesi kasir."));
  }, [sessionId, reload]);

  if (!session) return <Dialog title="Sesi kasir" onClose={onClose}>
    <div className="pos-report-body">{problem ? <p className="form-message" role="alert">{problem}</p> : <p className="muted" role="status">Memuat rincian…</p>}</div>
  </Dialog>;

  const sum = session.summary;
  const open = session.status === "open";
  const expected = String(session.expectedCash ?? "0");
  const usesCounter = Object.values(counts).some((value) => Number(value) > 0);
  const counted = !closing ? (session.countedCash == null ? null : String(session.countedCash))
    : usesCounter ? denominations.reduce((total, value) => addDecimal(total, mulDecimal(value, counts[value] || "0", 2), 2), "0.00")
      : parseIdrAmount(manual);
  const variance = counted === null ? null : subDecimal(counted, expected, 2);
  const differs = variance !== null && compareDecimal(variance, "0") !== 0;
  const status = posSessionStatusLabels[String(session.status)]?.label ?? String(session.status);

  function printReport() {
    const view = window.open(`/api/pos/sessions/${encodeURIComponent(sessionId)}/report`, "_blank");
    view?.addEventListener("load", () => view.print());
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (counted === null) { setProblem("Masukkan saldo kas fisik, per pecahan atau jumlah totalnya."); return; }
    if (differs && !notes.trim()) { setProblem("Terdapat selisih kas. Catatan penjelasan wajib diisi sebelum sesi ditutup."); return; }
    setBusy(true);
    setProblem("");
    try {
      await api(`/pos/sessions/${encodeURIComponent(sessionId)}/close`, {
        method: "POST", headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-close") },
        body: JSON.stringify({
          version: Number(session!.version ?? 1), countedCash: counted, notes,
          denominations: usesCounter ? Object.fromEntries(Object.entries(counts).filter(([, n]) => Number(n) > 0).map(([value, n]) => [value, Number(n)])) : undefined,
        }),
      });
      onClosed();
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menutup sesi.");
      setBusy(false);
    }
  }

  const row = (label: string, value: string, sign = "") => <tr>
    <td>{label}</td><td>{sign && compareDecimal(value, "0") !== 0 ? `${sign} ` : ""}{money(value)}</td>
  </tr>;

  return <Dialog title={`${closing ? "Tutup sesi" : "Sesi"} ${text(session.number)}`} size="wide" className="pos-report" onClose={onClose} busy={busy}
    description={`${text(session.branchName)} · ${text(session.warehouseName)} · Kasir ${text(session.cashierName)}`}>
    <form onSubmit={(event) => void submit(event)}>
      <div className="pos-report-body">
        {problem && <p className="form-message" role="alert">{problem}</p>}
        <dl className="pos-facts">
          <div><dt>Status</dt><dd>{status}</dd></div>
          <div><dt>Dibuka</dt><dd>{showDate(String(session.openedAt ?? ""), true)}</dd></div>
          <div><dt>Ditutup</dt><dd>{showDate(String(session.closedAt ?? ""), true)}</dd></div>
          <div><dt>Akun kas</dt><dd>{text(session.cashAccountName)}</dd></div>
        </dl>

        {closing && sum.draftCount > 0 && <p className="form-message" role="alert">
          Terdapat {sum.draftCount} transaksi draf. Selesaikan atau hapus sebelum menutup sesi. <Link href={`/pos/terminal?draftSessionId=${encodeURIComponent(sessionId)}#history`}>Lihat draf sesi ini</Link>
          {canMove && <button type="button" className="button" disabled={busy} onClick={() => void discardDrafts()}>Hapus seluruh draf</button>}
        </p>}

        <div className="pos-report-columns">
          <section>
            <h3>Rekonsiliasi kas</h3>
            <table className="pos-recon"><tbody>
              {row("Modal awal", String(session.openingFloat ?? "0"))}
              {row("Penerimaan tunai", sum.cashReceived, "+")}
              {row("Kembalian", sum.changeGiven, "−")}
              {row("Retur tunai", sum.cashRefunds, "−")}
              {row("Kas masuk", sum.cashIn, "+")}
              {row("Kas keluar", sum.cashOut, "−")}
              <tr className="strong"><td>Saldo kas menurut sistem</td><td>{money(expected)}</td></tr>
              {counted !== null && <tr><td>Saldo kas fisik</td><td>{money(counted)}</td></tr>}
              {variance !== null && <tr className={differs ? "strong bad" : "strong good"}>
                <td>{!differs ? "Selisih kas" : compareDecimal(variance, "0") > 0 ? "Selisih lebih" : "Selisih kurang"}</td>
                <td>{money(variance.replace(/^-/, ""))}</td>
              </tr>}
            </tbody></table>

            <h3>Ringkasan transaksi</h3>
            <table className="pos-recon"><tbody>
              {row(`Penjualan (${sum.saleCount} struk)`, sum.saleTotal)}
              {row("Termasuk potongan harga", sum.discountTotal)}
              {row("Termasuk pajak", sum.taxTotal)}
              {row(`Retur (${sum.returnCount})`, sum.returnTotal)}
              {sum.nonCash.map((total) => <tr key={total.method}><td>Non-tunai: {methodLabel(total.method)}</td><td>{money(total.amount)}</td></tr>)}
              <tr><td>Struk dibatalkan</td><td>{sum.voidCount}</td></tr>
              <tr><td>Transaksi draf</td><td>{sum.draftCount}</td></tr>
            </tbody></table>
          </section>

          <section>
            {closing && <>
              <h3>Penghitungan kas fisik</h3>
              <table className="pos-recon pos-denoms"><tbody>
                {denominations.map((value) => <tr key={value}>
                  <td>{money(value).replace(/,00$/, "")}</td>
                  <td><input inputMode="numeric" aria-label={`Jumlah lembar ${value}`} value={counts[value] ?? ""} placeholder="0"
                    onChange={(event) => { const next = event.currentTarget.value.replace(/\D/g, ""); setCounts((current) => ({ ...current, [value]: next })); }} /></td>
                  <td>{money(mulDecimal(value, counts[value] || "0", 2))}</td>
                </tr>)}
              </tbody></table>
              <label className="form-field"><span>Saldo kas fisik</span>
                <input inputMode="decimal" value={usesCounter ? money(counted ?? "0") : manual} readOnly={usesCounter} placeholder="Atau masukkan jumlah total"
                  onChange={(event) => { groupTyping(event.currentTarget, event.nativeEvent); setManual(event.currentTarget.value); setProblem(""); }} /></label>
              <label className="form-field"><span>Catatan penutupan{differs && " *"}</span>
                <textarea rows={3} value={notes} placeholder={differs ? "Jelaskan penyebab selisih" : ""} onChange={(event) => setNotes(event.target.value)} /></label>
            </>}
            {(!closing || !!session.cashMovements?.length) && <>
              <h3>Mutasi kas</h3>
              {!session.cashMovements?.length ? <p className="muted">Tidak ada mutasi kas.</p> : <table className="pos-recon"><tbody>
                {session.cashMovements.map((move) => <tr key={move.id}>
                  <td>{move.reason}<small>{showDate(move.createdAt, true)}</small></td>
                  <td>{move.direction === "in" ? "+" : "−"} {money(move.amount)}</td>
                </tr>)}
              </tbody></table>}
            </>}
            {!closing && !!session.notes && <><h3>Keterangan</h3><p>{String(session.notes)}</p></>}
          </section>
        </div>
      </div>
      <footer className="form-footer">
        {closing ? <>
          <button type="button" className="button outline" disabled={busy} onClick={onClose}>Batal</button>
          <button type="submit" className="button primary" disabled={busy || counted === null || sum.draftCount > 0}>{busy ? "Memproses…" : "Tutup sesi dan posting selisih"}</button>
        </> : <>
          <button type="button" className="button outline" onClick={printReport}><Printer /> Cetak laporan</button>
          {open && canMove && <button type="button" className="button" onClick={() => onMove(session)}><ArrowDownUp /> Kas masuk/keluar</button>}
          {open && canClose && <button type="button" className="button primary" onClick={onStartClose}><Lock /> Tutup sesi</button>}
        </>}
      </footer>
    </form>
  </Dialog>;
}
