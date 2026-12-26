"use client";

import { useEffect, useState } from "react";
import { ArrowDownUp, CircleAlert, Lock, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import {
  computePosCashVariance,
  computePosExpectedCash,
  makeF5IdempotencyKey,
  posSessionStatusLabels,
} from "@/lib/f5";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name: string };

export function PosSessionsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<Option[]>([]);
  const [showOpen, setShowOpen] = useState(false);
  const [moveTarget, setMoveTarget] = useState<Rec | null>(null);
  const [closeTarget, setCloseTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    api<{ data: Option[] }>("/warehouses").then((r) => setWarehouses(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/pos/sessions")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat sesi kasir."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "invoices_payments:create");
  const canPost = has(user, "invoices_payments:post");

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowOpen(true)}>
          <Plus size={15} /> Buka Sesi Kasir
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat sesi kasir…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada sesi kasir" description="Buka sesi kasir dengan modal awal sebelum melakukan transaksi POS." />
        : <DataTable rows={rows} title="Daftar sesi kasir" columns={[
          { key: "number", label: "Sesi", render: (r) => String(r.number ?? r.sessionNo ?? "Sesi") },
          { key: "branchName", label: "Cabang", render: (r) => String(r.branchName ?? "—") },
          { key: "cashierName", label: "Kasir", render: (r) => String(r.cashierName ?? "—") },
          { key: "openingFloat", label: "Modal awal", numeric: true, render: (r) => formatDecimal(String(r.openingFloat ?? "0")) },
          { key: "cashSales", label: "Penjualan tunai", numeric: true, render: (r) => formatDecimal(String(r.cashSales ?? "0")) },
          { key: "expectedCash", label: "Kas seharusnya", numeric: true, render: (r) => {
            const exp = String(r.expectedCash ?? computePosExpectedCash({
              openingFloat: String(r.openingFloat ?? "0"),
              cashSales: String(r.cashSales ?? "0"),
              cashIn: String(r.cashIn ?? "0"),
              cashOut: String(r.cashOut ?? "0"),
            }));
            return formatDecimal(exp);
          } },
          { key: "countedCash", label: "Hitung fisik", numeric: true, render: (r) => r.countedCash !== undefined && r.countedCash !== null ? formatDecimal(String(r.countedCash)) : "—" },
          { key: "variance", label: "Selisih", numeric: true, render: (r) => {
            if (r.countedCash === undefined || r.countedCash === null) return "—";
            const exp = String(r.expectedCash ?? computePosExpectedCash({
              openingFloat: String(r.openingFloat ?? "0"),
              cashSales: String(r.cashSales ?? "0"),
              cashIn: String(r.cashIn ?? "0"),
              cashOut: String(r.cashOut ?? "0"),
            }));
            const v = String(r.variance ?? computePosCashVariance(String(r.countedCash), exp));
            return <Status tone={v === "0.00" || v === "0" ? "good" : "bad"}>{formatDecimal(v)}</Status>;
          } },
          { key: "status", label: "Status", render: (r) => {
            const st = posSessionStatusLabels[String(r.status ?? "open")] ?? { label: String(r.status ?? "open") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => r.status === "open" ? (
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              {canCreate && (
                <button type="button" className="button" onClick={() => setMoveTarget(r)}>
                  <ArrowDownUp size={13} /> Kas masuk/keluar
                </button>
              )}
              {canPost && (
                <button type="button" className="button primary" onClick={() => setCloseTarget(r)}>
                  <Lock size={13} /> Tutup sesi
                </button>
              )}
            </div>
          ) : "—" },
        ]} />}

    {showOpen && (
      <DocumentForm
        title="Buka Sesi Kasir"
        submitLabel="Buka Sesi"
        fields={[
          { name: "branchId", label: "Cabang", kind: "select", required: true, value: branches[0]?.id ?? "", options: branches.map((b) => ({ value: b.id, label: b.name })) },
          { name: "warehouseId", label: "Gudang jual", kind: "select", required: true, value: warehouses[0]?.id ?? "", options: warehouses.map((w) => ({ value: w.id, label: w.name })) },
          { name: "openingFloat", label: "Modal awal (kas tunai)", kind: "decimal", required: true, value: "0.00" },
          { name: "notes", label: "Catatan", value: "" },
        ]}
        onClose={() => setShowOpen(false)}
        onSave={async (v) => {
          await api("/pos/sessions", { method: "POST", body: JSON.stringify(v) });
          setShowOpen(false);
          setNotice("Sesi kasir berhasil dibuka.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {moveTarget && (
      <DocumentForm
        title={`Kas Masuk/Keluar: ${String(moveTarget.number ?? "Sesi")}`}
        submitLabel="Simpan"
        fields={[
          { name: "direction", label: "Arah", kind: "select", required: true, value: "in", options: [{ value: "in", label: "Kas masuk" }, { value: "out", label: "Kas keluar" }] },
          { name: "amount", label: "Nominal", kind: "decimal", required: true, value: "0.00" },
          { name: "reason", label: "Alasan wajib", kind: "textarea", required: true, value: "" },
        ]}
        onClose={() => setMoveTarget(null)}
        onSave={async (v) => {
          await api(`/pos/sessions/${encodeURIComponent(moveTarget.id)}/cash-movement`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-cash") },
            body: JSON.stringify({
              version: Number(moveTarget.version ?? 1),
              direction: v.direction,
              amount: v.amount,
              reason: v.reason,
            }),
          });
          setMoveTarget(null);
          setNotice("Kas masuk/keluar dicatat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {closeTarget && (
      <DocumentForm
        title={`Tutup Sesi Kasir: ${String(closeTarget.number ?? "Sesi")}`}
        submitLabel="Tutup & Posting Selisih"
        fields={[
          { name: "countedCash", label: "Total uang tunai fisik", kind: "decimal", required: true, value: String(closeTarget.expectedCash ?? closeTarget.openingFloat ?? "0.00") },
          { name: "notes", label: "Catatan penutupan", kind: "textarea", value: "" },
        ]}
        onClose={() => setCloseTarget(null)}
        onSave={async (v) => {
          await api(`/pos/sessions/${encodeURIComponent(closeTarget.id)}/close`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-close") },
            body: JSON.stringify({
              version: Number(closeTarget.version ?? 1),
              countedCash: v.countedCash,
              notes: v.notes,
            }),
          });
          setCloseTarget(null);
          setNotice("Sesi kasir ditutup. Selisih (bila ada) telah diposting ke jurnal.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
