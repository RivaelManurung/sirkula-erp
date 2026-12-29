"use client";

import { today } from "@/lib/business-date";
import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { useState } from "react";
import { ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { EmptyState, Status } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal, parseIdrAmount } from "@/lib/decimal";

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function StampDutyScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [amount, setAmount] = useState("5.000.000");
  const [docType, setDocType] = useState("sales_invoice");
  const [referenceDate, setReferenceDate] = useState(() => today());
  const [result, setResult] = useState<Record<string, unknown> | null>(null);
  const [problem, setProblem] = useState("");

  async function check(e: React.FormEvent) {
    e.preventDefault();
    setProblem("");
    const parsed = parseIdrAmount(amount);
    if (parsed === null) { setProblem("Nominal harus berupa angka, contoh 5.000.000,00."); return; }
    try {
      const qs = new URLSearchParams({ amount: parsed, docType, referenceDate });
      const r = await api<{ data: Record<string, unknown> }>(`/tax/stamp-duty/check?${qs}`);
      setResult(r.data);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Gagal memeriksa ambang bea meterai.");
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  return <>
    <PageHeader title={screen.title} />
    <p className="muted" style={{ marginBottom: 12 }}>
      Pemeriksa ambang bea meterai dari konfigurasi sistem (tanpa integrasi e-meterai).
    </p>
    <form onSubmit={check} className="form-fields" style={{ maxWidth: 680, marginBottom: 16, alignItems: "end" }}>
      <label className="form-field"><span>Nominal dokumen *</span><input value={amount} onChange={(e) => setAmount(e.target.value)} required /></label>
      <label className="form-field"><span>Jenis dokumen</span>
        <Select value={docType} onChange={(e) => setDocType(e.target.value)}>
          <option value="sales_invoice">Faktur penjualan</option>
          <option value="vendor_bill">Tagihan pemasok</option>
          <option value="customer_receipt">Bukti terima pembayaran</option>
          <option value="payment">Bukti pembayaran</option>
        </Select></label>
      <label className="form-field"><span>Tanggal acuan</span><DateInput value={referenceDate} onChange={(e) => setReferenceDate(e.target.value)} /></label>
      <button type="submit" className="button primary" style={{ justifySelf: "start" }}>Periksa</button>
    </form>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {result && (
      <div style={{ padding: 16, border: "1px solid var(--border)", borderRadius: 8, maxWidth: 520 }}>
        <p style={{ marginBottom: 8 }}>
          Status: <Status tone={result.required ? "warn" : "good"}>{result.required ? "Wajib bea meterai" : "Di bawah ambang"}</Status>
        </p>
        <p className="muted">Ambang: <strong className="num">{formatDecimal(String(result.thresholdAmount ?? "0"))}</strong></p>
        {result.dutyAmount !== undefined && (
          <p className="muted">Tarif bea meterai: <strong className="num">{formatDecimal(String(result.dutyAmount ?? "0"))}</strong></p>
        )}
        {result.verified === false && <p className="muted" style={{ marginTop: 8 }}>Konfigurasi belum diverifikasi.</p>}
      </div>
    )}
  </>;
}
