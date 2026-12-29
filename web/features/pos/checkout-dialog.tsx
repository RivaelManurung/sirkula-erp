"use client";

import { Trash2 } from "lucide-react";
import { Dialog } from "@/components/dialog";
import { Select } from "@/components/select";
import { compareDecimal, groupTyping } from "@/lib/decimal";
import { posPaymentMethodLabels } from "@/lib/distribution-labels";
import { money } from "./money";

export type PaymentLine = {
  method: "cash" | "transfer" | "qris" | "edc";
  amount: string;
  bankAccountId: string;
  reference: string;
};

type Props = {
  total: string;
  paid: string;
  remaining: string;
  change: string;
  payments: PaymentLine[];
  banks: { id: string; name?: unknown }[];
  busy: boolean;
  problem: string;
  onChange: (payments: PaymentLine[]) => void;
  onSubmit: () => void;
  onClose: () => void;
};

const quickCash = ["20000", "50000", "100000"];

export function CheckoutDialog({ total, paid, remaining, change, payments, banks, busy, problem, onChange, onSubmit, onClose }: Props) {
  const patch = (index: number, value: Partial<PaymentLine>) => onChange(payments.map((line, at) => at === index ? { ...line, ...value } : line));
  const cash = payments.findIndex((line) => line.method === "cash");
  const short = compareDecimal(remaining, "0") > 0;

  return <Dialog title="Pembayaran" onClose={onClose} busy={busy}>
    <form onSubmit={(event) => { event.preventDefault(); if (!short) onSubmit(); }}>
      <fieldset disabled={busy} className="pos-pay">
        <div className="pos-pay-total"><span>Total tagihan</span><strong>{money(total)}</strong></div>
        {problem && <p className="form-message" role="alert">{problem}</p>}
        {payments.map((line, index) => <div key={index} className="pos-pay-line">
          <Select value={line.method} aria-label={`Metode pembayaran ${index + 1}`}
            onChange={(event) => patch(index, { method: event.target.value as PaymentLine["method"], bankAccountId: "" })}>
            {Object.entries(posPaymentMethodLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </Select>
          <input aria-label={`Nominal pembayaran ${index + 1}`} inputMode="decimal" value={line.amount} autoFocus={index === 0}
            onFocus={(event) => event.currentTarget.select()}
            onChange={(event) => { groupTyping(event.currentTarget, event.nativeEvent); patch(index, { amount: event.currentTarget.value }); }} />
          {payments.length > 1 && <button type="button" className="button icon-button" aria-label={`Hapus pembayaran ${index + 1}`}
            onClick={() => onChange(payments.filter((_, at) => at !== index))}><Trash2 /></button>}
          {line.method !== "cash" && <div className="pos-pay-bank"><Select value={line.bankAccountId} aria-label={`Rekening pembayaran ${index + 1}`}
            onChange={(event) => patch(index, { bankAccountId: event.target.value })}>
            <option value="">{banks.length ? "Pilih rekening tujuan" : "Rekening cabang belum tersedia"}</option>
            {banks.map((bank) => <option key={bank.id} value={bank.id}>{String(bank.name ?? "Rekening")}</option>)}
          </Select></div>}
        </div>)}
        <div className="pos-quick">
          {cash >= 0 && <>
            <button type="button" className="button" onClick={() => patch(cash, { amount: money(total) })}>Uang pas</button>
            {quickCash.filter((value) => compareDecimal(value, total) > 0).map((value) =>
              <button key={value} type="button" className="button" onClick={() => patch(cash, { amount: money(value) })}>{money(value).replace(/,00$/, "")}</button>)}
          </>}
          <button type="button" className="button outline" onClick={() => onChange([...payments, { method: "qris", amount: money(remaining), bankAccountId: "", reference: "" }])}>+ Metode lain</button>
        </div>
        <dl className="pos-pay-summary">
          <div><dt>Dibayar</dt><dd>{money(paid)}</dd></div>
          <div className={short ? "short" : "change"}><dt>{short ? "Kurang" : "Kembalian"}</dt><dd>{money(short ? remaining : change)}</dd></div>
        </dl>
      </fieldset>
      <footer className="form-footer">
        <button type="button" className="button outline" disabled={busy} onClick={onClose}>Batal</button>
        <button type="submit" className="button primary" disabled={busy || short}>{busy ? "Memproses…" : "Selesaikan pembayaran"}</button>
      </footer>
    </form>
  </Dialog>;
}
