"use client";

import { useState, useCallback } from "react";
import { CircleAlert, CreditCard, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { chequeStatusLabels } from "@/lib/asset-budget-labels";
import { named, post, text, useList, useOptions, type Row } from "./common";
import { Toast } from "@/components/toast";

const directions = [{ value: "incoming", label: "Diterima dari pelanggan" }, { value: "outgoing", label: "Diberikan ke pemasok" }];
const actions = { deposit: "Setor", clear: "Cair", bounce: "Tolak" } as const;
type Action = keyof typeof actions;

export function PostDatedChequesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const { rows, problem, reload } = useList("/post-dated-cheques");
  const branches = useOptions("/branches");
  const parties = useOptions("/parties?limit=200");
  const banks = useOptions("/bank-accounts");
  const [creating, setCreating] = useState(false);
  const [move, setMove] = useState<{ row: Row; action: Action } | null>(null);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const done = (message: string) => { setCreating(false); setMove(null); setNotice(message); reload(); };
  const button = (row: Row, action: Action) =>
    <button type="button" className="button" onClick={() => setMove({ row, action })}>{actions[action]}</button>;

  return <>
    <PageHeader title={screen.title}>
      {has(user, "invoices_payments:create") && <button type="button" className="button primary" onClick={() => setCreating(true)}><Plus size={15} /> Catat giro</button>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat giro…" />
      : rows.length === 0 ? <EmptyState icon={CreditCard} title="Belum ada giro mundur" description="Pelunasan tetap dicatat lewat penerimaan atau pembayaran saat giro cair." />
        : <DataTable listTools rows={rows} title="Giro dan cek mundur" columns={[
          { key: "number", label: "Nomor giro", render: (r) => text(r.number) },
          { key: "direction", label: "Arah", render: (r) => r.direction === "outgoing" ? "Keluar" : "Masuk" },
          { key: "partyName", label: "Pihak", render: (r) => text(r.partyName) },
          { key: "branchName", label: "Cabang", render: (r) => text(r.branchName) },
          { key: "bankName", label: "Bank penerbit", render: (r) => text(r.bankName) },
          { key: "bankAccountName", label: "Rekening setor", render: (r) => text(r.bankAccountName) },
          { key: "dueDate", label: "Jatuh tempo", render: (r) => text(r.dueDate) },
          { key: "amount", label: "Nilai", numeric: true, render: (r) => formatDecimal(String(r.amount)) },
          { key: "status", label: "Status", render: (r) => <Status tone={chequeStatusLabels[String(r.status)]?.tone}>{chequeStatusLabels[String(r.status)]?.label ?? text(r.status)}</Status> },
          { key: "bounceReason", label: "Alasan tolak", render: (r) => text(r.bounceReason) },
          { key: "actions", label: "Aksi", render: (r) => has(user, "invoices_payments:post") ? <div className="header-actions">
            {r.status === "received" && button(r, "deposit")}
            {r.status === "deposited" && <>{button(r, "clear")}{button(r, "bounce")}</>}
          </div> : "—" },
        ]} />}

    {creating && <DocumentForm title="Catat giro mundur"
      fields={[
        { name: "number", label: "Nomor giro", required: true },
        { name: "direction", label: "Arah", kind: "select", required: true, value: "incoming", options: directions },
        { name: "branchId", label: "Cabang", kind: "select", required: true, options: named(branches) },
        { name: "partyId", label: "Pihak", kind: "select", required: true, options: named(parties) },
        { name: "bankName", label: "Bank penerbit" },
        { name: "chequeDate", label: "Tanggal giro", kind: "date", required: true },
        { name: "dueDate", label: "Jatuh tempo", kind: "date", required: true },
        { name: "amount", label: "Nilai", kind: "decimal", required: true },
        { name: "notes", label: "Catatan", kind: "textarea" },
      ]}
      onClose={() => setCreating(false)}
      onSave={async (values) => { await post("/post-dated-cheques", values); done("Giro dicatat."); }} />}

    {move && <DocumentForm title={`${actions[move.action]} giro ${text(move.row.number)}`} submitLabel={actions[move.action]}
      fields={[
        { name: "date", label: "Tanggal", kind: "date", required: true },
        ...(move.action === "deposit" ? [{ name: "bankAccountId", label: "Rekening setor", kind: "select" as const,
          required: move.row.direction === "incoming", options: named(banks.filter((b) => b.branchId === move.row.branchId)) }] : []),
        ...(move.action === "bounce" ? [{ name: "reason", label: "Alasan ditolak", kind: "textarea" as const, required: true }] : []),
      ]}
      onClose={() => setMove(null)}
      onSave={async (values) => {
        await post(`/post-dated-cheques/${encodeURIComponent(move.row.id)}/${move.action}`, { ...values, version: move.row.version });
        done("Status giro diperbarui.");
      }} />}
  </>;
}
