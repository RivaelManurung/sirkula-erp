"use client";

import Link from "next/link";
import { useEffect, useState, useCallback } from "react";
import { ArrowDownUp, CircleAlert, Lock, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import {
  makeF5IdempotencyKey,
  posSessionStatusLabels,
} from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name: string };
type Account = Option & { accountType?: string; frozen?: boolean; isControl?: boolean };

export function PosSessionsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<(Option & { branchId?: string; type?: string })[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const cashAccounts = accounts.filter((account) => account.accountType === "cash");
  const [showOpen, setShowOpen] = useState(false);
  const [moveTarget, setMoveTarget] = useState<Rec | null>(null);
  const [closeTarget, setCloseTarget] = useState<Rec | null>(null);
  const [hasDraftConflict, setHasDraftConflict] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    api<{ data: (Option & { type?: string })[] }>("/warehouses?active=true")
      // Stok karantina dan transit tidak boleh dijual.
      .then((r) => setWarehouses((r.data ?? []).filter((w) => w.type === "regular"))).catch(() => undefined);
    api<{ data: Account[] }>("/accounts?isGroup=false&active=true")
      .then((r) => setAccounts((r.data ?? []).filter((account) => !account.frozen && !account.isControl)))
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/pos/sessions")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat sesi kasir."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["pos:create", "pos:post"]);
  const canPost = has(user, "pos:post");

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowOpen(true)}>
          <Plus size={15} /> Buka Sesi Kasir
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat sesi kasir…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada sesi kasir" description="Buka sesi kasir dengan modal awal sebelum melakukan transaksi POS." />
        : <DataTable rows={rows} title="Daftar sesi kasir" columns={[
          { key: "number", label: "Sesi", render: (r) => String(r.number ?? r.sessionNo ?? "Sesi") },
          { key: "branchName", label: "Cabang", render: (r) => String(r.branchName ?? "—") },
          { key: "cashierName", label: "Kasir", render: (r) => String(r.cashierName ?? "—") },
          { key: "openingFloat", label: "Modal awal", numeric: true, render: (r) => formatDecimal(String(r.openingFloat ?? "0")) },
          { key: "expectedCash", label: "Kas seharusnya", numeric: true, render: (r) => formatDecimal(String(r.expectedCash ?? "0")) },
          { key: "countedCash", label: "Hitung fisik", numeric: true, render: (r) => r.countedCash !== undefined && r.countedCash !== null ? formatDecimal(String(r.countedCash)) : "—" },
          { key: "varianceAmount", label: "Selisih", numeric: true, render: (r) => {
            if (r.varianceAmount === undefined || r.varianceAmount === null) return "—";
            const v = String(r.varianceAmount);
            return <Status tone={/^-?0(\.0+)?$/.test(v) ? "good" : "bad"}>{formatDecimal(v)}</Status>;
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
                <button type="button" className="button primary" onClick={() => { setHasDraftConflict(false); setCloseTarget(r); }}>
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
          { name: "warehouseId", label: "Gudang jual (menentukan cabang)", kind: "select", required: true, value: warehouses[0]?.id ?? "", options: warehouses.map((w) => ({ value: w.id, label: [w.name, branches.find((b) => b.id === w.branchId)?.name].filter(Boolean).join(" — ") })) },
          { name: "cashAccountId", label: "Akun kas", kind: "select", required: true, value: cashAccounts[0]?.id ?? "", options: cashAccounts.map((a) => ({ value: a.id, label: a.code ? `${a.code} — ${a.name}` : a.name })) },
          { name: "openingFloat", label: "Modal awal (kas tunai)", kind: "decimal", required: true, value: "0.00" },
          { name: "notes", label: "Catatan", value: "" },
        ]}
        onClose={() => setShowOpen(false)}
        onSave={async (v) => {
          if (!v.warehouseId || !v.cashAccountId) throw new Error("Pilih gudang jual dan akun kas.");
          const branchId = warehouses.find((w) => w.id === v.warehouseId)?.branchId;
          await api("/pos/sessions", { method: "POST", body: JSON.stringify({ ...v, branchId }) });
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
          { name: "counterAccountId", label: "Akun lawan", kind: "select", required: true,
            options: accounts.filter((account) => account.id !== moveTarget.cashAccountId)
              .map((account) => ({ value: account.id, label: account.code ? `${account.code} — ${account.name}` : account.name })) },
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
              counterAccountId: v.counterAccountId,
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
          { name: "countedCash", label: "Total uang tunai fisik", kind: "decimal", required: true, value: "" },
          { name: "notes", label: "Catatan penutupan", kind: "textarea", value: "" },
        ]}
        onClose={() => setCloseTarget(null)}
        renderErrorDetails={() => hasDraftConflict && <p>
          <Link className="button" href={`/pos/terminal?draftSessionId=${encodeURIComponent(closeTarget.id)}#history`}>Lihat draf sesi ini</Link>
        </p>}
        onSave={async (v) => {
          setHasDraftConflict(false);
          try {
            await api(`/pos/sessions/${encodeURIComponent(closeTarget.id)}/close`, {
              method: "POST",
              headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-close") },
              body: JSON.stringify({
                version: Number(closeTarget.version ?? 1),
                countedCash: v.countedCash,
                notes: v.notes,
              }),
            });
          } catch (failure) {
            setHasDraftConflict(failure instanceof ApiError && failure.status === 409 && /\b(?:draft|draf)\b/i.test(failure.message));
            throw failure;
          }
          setCloseTarget(null);
          setNotice("Sesi kasir ditutup. Selisih (bila ada) telah diposting ke jurnal.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
