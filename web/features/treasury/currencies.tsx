"use client";

import { useState, useCallback } from "react";
import { Banknote, CircleAlert, Plus, RefreshCw, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm, type Field } from "@/components/document-form";
import { useSession } from "@/components/session";
import { api, apiAll, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { accountOptions, named, periodField, post, rateInput, text, useList, useOptions, type Row } from "./common";
import { Toast } from "@/components/toast";

export function CurrenciesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const currencies = useList("/currencies");
  const rates = useList("/exchange-rates");
  const revaluations = useList("/fx/revaluations");
  const branches = useOptions("/branches");
  const accounts = useOptions("/accounts");
  const invoices = useOptions("/sales-invoices?status=posted");
  const [form, setForm] = useState<"currency" | "rate" | "revalue" | "realized" | null>(null);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const done = (message: string) => { setForm(null); setNotice(message); currencies.reload(); rates.reload(); revaluations.reload(); };
  const foreign = (currencies.rows ?? []).filter((c) => c.code !== "IDR")
    .map((c) => ({ value: String(c.code), label: `${String(c.code)} · ${String(c.name)}` }));
  const cashAccounts = accounts.filter((a) => a.isGroup !== true && (a.accountType === "bank" || a.accountType === "cash"));
  const gainLoss: Field = { name: "gainLossAccountId", label: "Akun selisih kurs", kind: "select",
    options: accountOptions(accounts, (a) => a.rootType === "income" || a.rootType === "expense"), hint: "Kosongkan untuk akun pemetaan bawaan." };
  const open = invoices.filter((i) => /^[^-]*[1-9]/.test(String(i.outstandingAmount ?? "")));
  const problem = currencies.problem || rates.problem || revaluations.problem;

  return <>
    <PageHeader title={screen.title}>
      {has(user, "accounting:post") && <>
        <button type="button" className="button" onClick={() => setForm("realized")}>Selisih terealisasi</button>
        <button type="button" className="button" onClick={() => setForm("revalue")}><RefreshCw size={15} /> Revaluasi</button>
      </>}
      {has(user, "accounting:create") && <>
        <button type="button" className="button" onClick={() => setForm("currency")}>Tambah mata uang</button>
        <button type="button" className="button primary" onClick={() => setForm("rate")}><Plus size={15} /> Catat kurs</button>
      </>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rates.rows ? <EmptyState icon={CircleAlert} title="Memuat kurs…" />
      : rates.rows.length === 0 ? <EmptyState icon={Banknote} title="Belum ada kurs" />
        : <DataTable rows={rates.rows} title="Kurs harian" columns={[
          { key: "rateDate", label: "Tanggal", render: (r) => text(r.rateDate) },
          { key: "currencyCode", label: "Mata uang", render: (r) => text(r.currencyCode) },
          { key: "rate", label: "Kurs (Rp)", numeric: true, render: (r) => formatDecimal(String(r.rate)) },
          { key: "source", label: "Sumber", render: (r) => text(r.source).replace(/^./, (letter) => letter.toUpperCase()) },
          { key: "note", label: "Catatan", render: (r) => text(r.note) },
        ]} />}

    {!!currencies.rows?.length && <DataTable rows={currencies.rows.map((c) => ({ ...c, id: String(c.code) }) as Row)} title="Mata uang" columns={[
      { key: "code", label: "Kode", render: (r) => text(r.code) },
      { key: "name", label: "Nama", render: (r) => text(r.name) },
      { key: "symbol", label: "Simbol", render: (r) => text(r.symbol) },
      { key: "active", label: "Status", render: (r) => r.active ? <Status tone="good">Aktif</Status> : <Status>Nonaktif</Status> },
    ]} />}

    {!!revaluations.rows?.length && <DataTable rows={revaluations.rows} title="Riwayat revaluasi" columns={[
      { key: "period", label: "Periode", render: (r) => text(r.period) },
      { key: "branchName", label: "Cabang", render: (r) => text(r.branchName) },
      { key: "currencyCode", label: "Mata uang", render: (r) => text(r.currencyCode) },
      { key: "closingRate", label: "Kurs penutup", numeric: true, render: (r) => formatDecimal(String(r.closingRate)) },
      { key: "totalFxDiff", label: "Laba (rugi)", numeric: true, render: (r) => formatDecimal(String(r.totalFxDiff)) },
    ]} />}

    {form === "currency" && <DocumentForm title="Tambah mata uang"
      fields={[{ name: "code", label: "Kode (3 huruf)", required: true }, { name: "name", label: "Nama", required: true }, { name: "symbol", label: "Simbol" }]}
      onClose={() => setForm(null)}
      onSave={async (values) => { await post("/currencies", values); done("Mata uang ditambahkan."); }} />}

    {form === "rate" && <DocumentForm title="Catat kurs"
      fields={[
        { name: "currencyCode", label: "Mata uang", kind: "select", required: true, options: foreign },
        { name: "rateDate", label: "Tanggal", kind: "date", required: true },
        { name: "rate", label: "Rupiah per 1 unit", required: true, hint: "Contoh: 16.250,5" },
        { name: "note", label: "Catatan" },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => { await post("/exchange-rates", { ...values, rate: rateInput(values.rate) }); done("Kurs disimpan."); }} />}

    {form === "revalue" && <DocumentForm title="Revaluasi akhir periode" submitLabel="Posting revaluasi"
      description="Isi saldo valas tiap rekening pada akhir periode. Sekali per cabang, periode, dan mata uang."
      fields={[
        { name: "branchId", label: "Cabang", kind: "select", required: true, options: named(branches) },
        periodField,
        { name: "currencyCode", label: "Mata uang", kind: "select", required: true, options: foreign },
        { name: "closingRate", label: "Kurs penutup", hint: "Kosongkan untuk kurs terakhir pada periode itu." },
        gainLoss,
        ...cashAccounts.map((a): Field => ({ name: `bal:${a.id}`, label: `Saldo valas ${String(a.code)} · ${String(a.name)}`, kind: "decimal" })),
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const balances = cashAccounts.filter((a) => values[`bal:${a.id}`])
          .map((a) => ({ accountId: a.id, amountCurrency: values[`bal:${a.id}`] }));
        const result = await api<{ data: { alreadyRun: boolean } }>("/fx/revaluations/run", { method: "POST", body: JSON.stringify({
          branchId: values.branchId, period: values.period, currencyCode: values.currencyCode,
          closingRate: rateInput(values.closingRate), gainLossAccountId: values.gainLossAccountId, balances,
        }) });
        done(result.data.alreadyRun ? "Periode ini sudah pernah direvaluasi; tidak ada jurnal baru." : "Revaluasi diposting.");
      }} />}

    {form === "realized" && <DocumentForm title="Selisih kurs terealisasi" submitLabel="Posting"
      description="Menyesuaikan nilai rupiah faktur ke kurs pelunasan sebelum penerimaan dicatat."
      fields={[
        { name: "invoiceId", label: "Faktur", kind: "select", required: true,
          options: open.map((i) => ({ value: i.id, label: `${text(i.docNumber)} · ${text(i.customerName)}` })) },
        { name: "postingDate", label: "Tanggal", kind: "date", required: true },
        { name: "currencyCode", label: "Mata uang", kind: "select", required: true, options: foreign },
        { name: "amountCurrency", label: "Nilai valas dilunasi", kind: "decimal", required: true },
        { name: "originalRate", label: "Kurs saat faktur", required: true },
        { name: "settlementRate", label: "Kurs pelunasan", required: true },
        { name: "reference", label: "Referensi pelunasan", required: true, hint: "Referensi yang sama tidak diposting dua kali." },
        gainLoss,
      ]}
      onClose={() => setForm(null)}
      onSave={async ({ invoiceId, ...values }) => {
        const invoice = open.find((i) => i.id === invoiceId);
        if (!invoice) throw new Error("Faktur tidak ditemukan.");
        // API buku pembantu tidak bisa menyaring per dokumen, jadi akun piutang dicari di sini.
        const { data } = await apiAll<Row>(`/open-items?kind=receivable&partyId=${encodeURIComponent(String(invoice.customerId))}`);
        const item = data.find((entry) => entry.targetType === "sales_invoice" && entry.targetId === invoiceId);
        if (!item) throw new Error("Piutang faktur ini tidak ditemukan.");
        await post("/fx/realized-diff", { ...values, originalRate: rateInput(values.originalRate), settlementRate: rateInput(values.settlementRate),
          branchId: invoice.branchId, partyId: invoice.customerId, accountId: item.accountId,
          targetType: "sales_invoice", targetId: invoiceId });
        done("Selisih kurs dicatat.");
      }} />}
  </>;
}
