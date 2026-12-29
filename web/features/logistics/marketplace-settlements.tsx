"use client";

import { useEffect, useState, useCallback } from "react";
import { CheckCircle2, CircleAlert, Plus, ShieldAlert, Store } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal, parseIdrAmount } from "@/lib/decimal";
import { computeSettlementDiff, settlementStatusLabels, sumF6Decimals } from "@/lib/asset-budget-labels";
import { Toast } from "@/components/toast";

type Settlement = {
  id: string; number: string; branchName: string; customerName: string; platform: string; period: string; payoutDate: string;
  grossAmount: string; feeAmount: string; shippingAmount: string; taxAmount: string; pph22Amount: string; netPayout: string;
  status: string; journalNumber: string; version: number;
};
type Named = { id: string; name: string };

const amountKeys = ["grossAmount", "feeAmount", "shippingAmount", "taxAmount", "pph22Amount"] as const;
const amountLabels = ["Bruto", "Fee", "Ongkir", "Pajak", "PPh 22"];

/** Tiap baris: nomor faktur; bruto; fee; ongkir; pajak; PPh 22 (pemisah titik koma atau tab). */
function parseReport(raw: string) {
  return raw.split("\n").map((l) => l.trim()).filter(Boolean).map((text, index) => {
    const [orderRef, ...values] = text.split(/[;\t]/).map((p) => p.trim());
    const amounts = amountKeys.map((_, i) => {
      const amount = parseIdrAmount(values[i] || "0");
      if (amount === null) throw new Error(`Baris ${index + 1}: nilai ${amountLabels[i]} tidak valid.`);
      return amount;
    });
    return { orderRef, ...Object.fromEntries(amountKeys.map((key, i) => [key, amounts[i]])) } as Record<"orderRef" | typeof amountKeys[number], string>;
  });
}

export function MarketplaceSettlementsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Settlement[]>();
  const [branches, setBranches] = useState<Named[]>([]);
  const [customers, setCustomers] = useState<Named[]>([]);
  const [bankAccounts, setBankAccounts] = useState<Named[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [confirm, setConfirm] = useState<Settlement | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const load = (url: string, set: (rows: Named[]) => void) => api<{ data: Named[] }>(url).then((r) => set(r.data ?? [])).catch(() => undefined);
    load("/branches", setBranches);
    load("/parties?kind=customer&limit=200", setCustomers);
    load("/bank-accounts", setBankAccounts);
  }, []);

  useEffect(() => {
    api<{ data: Settlement[] }>("/marketplace-settlements")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: Error) => { setRows([]); setProblem(e.message); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "invoices_payments:create");
  const canPost = has(user, "invoices_payments:post");
  const options = (list: Named[]) => list.map((x) => ({ value: x.id, label: x.name }));
  const money = (key: keyof Settlement & string, label: string) => ({ key, label, numeric: true, render: (r: Settlement) => formatDecimal(String(r[key])) });

  return <>
    <PageHeader title={screen.title}>
      {canCreate && <button type="button" className="button primary" onClick={() => setShowCreate(true)}><Plus size={15} /> Input settlement</button>}
    </PageHeader>
    <p className="notice" role="status">Bruto − fee − ongkir − pajak − PPh 22 = dana cair. Tarif PPh 22 dari konfigurasi bertanggal efektif (belum diverifikasi).</p>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat settlement…" />
      : rows.length === 0 ? <EmptyState icon={Store} title="Belum ada settlement marketplace" description="Masukkan laporan pencairan untuk mencocokkan faktur dan dana cair." />
      : <DataTable rows={rows} title="Settlement marketplace" columns={[
        { key: "number", label: "Nomor", nowrap: true, render: (r) => r.number },
        { key: "platform", label: "Platform", render: (r) => r.platform },
        { key: "period", label: "Periode", nowrap: true, render: (r) => /^\d{4}-\d{2}$/.test(r.period) ? new Intl.DateTimeFormat("id-ID", { month: "short", year: "numeric", timeZone: "UTC" }).format(new Date(`${r.period}-01T00:00:00Z`)) : r.period },
        { key: "payoutDate", label: "Tanggal cair", nowrap: true, render: (r) => r.payoutDate },
        { key: "branchName", label: "Cabang", nowrap: true, render: (r) => r.branchName },
        money("grossAmount", "Bruto"), { ...money("feeAmount", "Biaya"), detailOnly: true }, { ...money("shippingAmount", "Ongkir"), detailOnly: true },
        { ...money("taxAmount", "Pajak"), detailOnly: true }, { ...money("pph22Amount", "PPh 22"), detailOnly: true }, money("netPayout", "Dana cair"),
        { key: "status", label: "Status", render: (r) => <Status tone={settlementStatusLabels[r.status]?.tone}>{settlementStatusLabels[r.status]?.label ?? r.status}</Status> },
        { key: "journalNumber", label: "Jurnal", nowrap: true, render: (r) => r.journalNumber || "—" },
        { key: "actions", label: "Aksi", render: (r) => canPost && r.status === "draft"
          ? <button type="button" className="button primary" onClick={() => setConfirm(r)}><CheckCircle2 size={14} /> Rekonsiliasi</button> : null },
      ]} />}

    {showCreate && <DocumentForm
      title="Input settlement marketplace"
      description="Total potongan dihitung dari baris laporan. Isi dana cair sesuai mutasi bank."
      submitLabel="Simpan draf"
      fields={[
        { name: "branchId", label: "Cabang", kind: "select", required: true, options: options(branches) },
        { name: "customerId", label: "Pelanggan marketplace", kind: "select", required: true, options: options(customers) },
        { name: "platform", label: "Platform", required: true },
        { name: "period", label: "Periode (YYYY-MM)", required: true },
        { name: "payoutDate", label: "Tanggal dana cair", kind: "date", required: true },
        { name: "bankAccountId", label: "Rekening penerima", kind: "select", required: true, options: options(bankAccounts) },
        { name: "report", label: "Baris laporan", kind: "textarea", required: true, hint: "Satu baris per faktur: nomor faktur; bruto; fee; ongkir; pajak; PPh 22" },
        { name: "netPayout", label: "Dana cair diterima", kind: "decimal", required: true },
      ]}
      onClose={() => setShowCreate(false)}
      onSave={async ({ report, ...values }) => {
        const lines = parseReport(String(report));
        const totals = Object.fromEntries(amountKeys.map((key) => [key, sumF6Decimals(lines.map((l) => l[key]))])) as Record<typeof amountKeys[number], string>;
        const check = computeSettlementDiff({ ...totals, netPayout: String(values.netPayout) });
        if (!check.balanced) throw new Error(`Dana cair tidak seimbang. Seharusnya ${formatDecimal(check.expectedNet)} (selisih ${formatDecimal(check.variance)}).`);
        await api("/marketplace-settlements", { method: "POST", body: JSON.stringify({ ...values, ...totals, lines }) });
        setShowCreate(false);
        setNotice("Draf settlement disimpan.");
        setRevision((x) => x + 1);
      }}
    />}

    {confirm && <DocumentForm
      title="Rekonsiliasi settlement"
      description={`${confirm.number}: faktur dilunasi, PPh 22 dicatat, dan jurnal dana cair ${formatDecimal(confirm.netPayout)} diposting.`}
      submitLabel="Rekonsiliasi"
      fields={[]}
      onClose={() => setConfirm(null)}
      onSave={async () => {
        await api(`/marketplace-settlements/${encodeURIComponent(confirm.id)}/reconcile`, {
          method: "POST",
          headers: { "Idempotency-Key": `mp-rec-${confirm.id}-${confirm.version}` },
          body: JSON.stringify({ version: confirm.version }),
        });
        setConfirm(null);
        setNotice("Settlement direkonsiliasi.");
        setRevision((x) => x + 1);
      }}
    />}
  </>;
}
