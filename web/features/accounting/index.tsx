"use client";

import { Download, Printer } from "lucide-react";
import { api, has } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { choices, field, idPath, options, pairs, q, reason, statusColumn } from "@/lib/screen-fields";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";

function findScreen(path: string) {
  return screens.find((item) => item.path === path)!;
}

const journalStatuses = { draft: "Draft", posted: "Terposting", reversed: "Dibalik", cancelled: "Dibatalkan" };

export function JournalsScreen() {
  const user = useSession();
  const canCreate = has(user, "accounting:create");
  const canPost = has(user, "accounting:post");
  const canReverse = has(user, ["accounting:cancel", "accounting:post"]);
  const screen = findScreen("/keuangan/jurnal");
  return <ResourceList screen={screen} config={{
    endpoint: "/journals",
    item: "Jurnal",
    paged: true,
    detailEndpoint: (r) => idPath("/journals", r),
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", memo: "Keterangan" }),
      { key: "totalDebit", label: "Total debit", numeric: true, render: (r: Row) => formatDecimal(str(r, "totalDebit") || "0.00") },
      statusColumn("status", "Status", journalStatuses, ["posted"], ["draft"], ["reversed", "cancelled"]),
    ],
    details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", status: "Status", memo: "Keterangan", lines: "Baris jurnal" }),
    filters: [
      q("Cari nomor atau keterangan"),
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "status", label: "Semua status", options: choices(journalStatuses) },
    ],
    create: canCreate ? async () => {
      const { data } = await api<{ data: Row[] | null }>("/accounts?isGroup=false&active=true");
      const accountOptions = (data ?? []).map((item) => ({ value: item.id, label: `${str(item, "code")} — ${str(item, "name")}` }));
      return {
        title: "Buat draft jurnal umum",
        path: "/journals",
        description: "Minimal dua baris seimbang (debit = kredit). Akun kontrol, grup, beku, dan nonaktif ditolak saat posting.",
        fields: [
          field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
          field("postingDate", "Tanggal posting", { kind: "date", required: true }),
          field("debitAccountId", "Akun debit", { kind: "select", required: true, options: accountOptions }),
          field("creditAccountId", "Akun kredit", { kind: "select", required: true, options: accountOptions }),
          field("amount", "Nominal", { kind: "decimal", required: true }),
          field("memo", "Keterangan", { kind: "textarea" }),
        ],
        mapValues: (v) => ({
          branchId: v.branchId,
          postingDate: v.postingDate,
          memo: v.memo,
          lines: [
            { accountId: v.debitAccountId, branchId: v.branchId, debit: v.amount, credit: "0.00", memo: v.memo },
            { accountId: v.creditAccountId, branchId: v.branchId, debit: "0.00", credit: v.amount, memo: v.memo },
          ],
        }),
      };
    } : undefined,
    actions: (row) => {
      const status = str(row, "status");
      const version = row.version;
      const list = [];
      if (status === "draft" && canPost) {
        list.push({
          label: "Posting",
          edit: () => ({
            title: `Posting jurnal ${str(row, "number") || row.id}`,
            description: "Jurnal akan masuk buku besar dan tidak bisa diubah langsung.",
            label: "Posting",
            path: `${idPath("/journals", row)}/post`,
            idempotent: true, versioned: true, extra: { version }, fields: [],
          }),
        });
      }
      if (status === "posted" && canReverse) {
        list.push({
          label: "Balik jurnal",
          edit: () => ({
            title: `Balik jurnal ${str(row, "number") || row.id}`,
            description: "Jurnal pembalik akan dibuat dan diposting. Setiap jurnal hanya dapat dibalik sekali.",
            label: "Buat jurnal balik",
            path: `${idPath("/journals", row)}/reverse`,
            idempotent: true, versioned: true, extra: { version },
            fields: [field("postingDate", "Tanggal jurnal balik", { kind: "date", required: true }), reason(true)],
          }),
        });
      }
      return list;
    },
  }} />;
}

export function JournalTemplatesScreen() {
  const user = useSession();
  const canCreate = has(user, "accounting:create");
  const screen = findScreen("/keuangan/template-jurnal");
  return <ResourceList screen={screen} config={{
    endpoint: "/journal-templates",
    item: "Template jurnal",
    columns: pairs({ code: "Kode", name: "Nama", memo: "Keterangan" }),
    filters: [q("Cari kode atau nama")],
    create: canCreate ? async () => {
      const { data } = await api<{ data: Row[] | null }>("/accounts?isGroup=false&active=true");
      const accountOptions = (data ?? []).map((item) => ({ value: item.id, label: `${str(item, "code")} — ${str(item, "name")}` }));
      return {
        title: "Tambah template jurnal",
        path: "/journal-templates",
        fields: [
          field("code", "Kode", { required: true }),
          field("name", "Nama", { required: true }),
          field("debitAccountId", "Akun debit default", { kind: "select", required: true, options: accountOptions }),
          field("creditAccountId", "Akun kredit default", { kind: "select", required: true, options: accountOptions }),
          field("memo", "Keterangan", { kind: "textarea" }),
        ],
        mapValues: (v) => ({
          code: v.code,
          name: v.name,
          memo: v.memo,
          lines: [
            { accountId: v.debitAccountId, side: "debit" },
            { accountId: v.creditAccountId, side: "credit" },
          ],
        }),
      };
    } : undefined,
    actions: (row) => canCreate ? [{
      label: "Buat draft dari template",
      edit: () => ({
        title: `Buat draft — ${str(row, "name")}`,
        path: `${idPath("/journal-templates", row)}/create-draft`,
        fields: [
          field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
          field("postingDate", "Tanggal posting", { kind: "date", required: true }),
        ],
      }),
    }] : [],
  }} />;
}

export function FinanceOpeningsScreen() {
  const user = useSession();
  const canPost = has(user, "accounting:post");
  const canCancel = has(user, "accounting:cancel");
  const screen = findScreen("/keuangan/saldo-awal");
  return <ResourceList screen={screen} config={{
    endpoint: "/finance-openings",
    item: "Saldo awal keuangan",
    detailEndpoint: (r) => idPath("/finance-openings", r),
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", notes: "Catatan" }),
      statusColumn("status", "Status", journalStatuses, ["posted"], ["draft"], ["cancelled"]),
    ],
    details: pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", status: "Status", notes: "Catatan", lines: "Baris saldo awal" }),
    filters: [{ key: "branchId", label: "Semua cabang", options: options(user.branches) }],
    actions: (row) => {
      const status = str(row, "status");
      const version = row.version;
      const list = [];
      if (status === "draft" && canPost) {
        list.push({
          label: "Posting",
          edit: () => ({
            title: `Posting ${str(row, "number") || row.id}`,
            path: `${idPath("/finance-openings", row)}/post`,
            idempotent: true, versioned: true, extra: { version }, fields: [],
          }),
        });
      }
      if (status === "posted" && canCancel) {
        list.push({
          label: "Batalkan",
          edit: () => ({
            title: `Batalkan ${str(row, "number") || row.id}`,
            path: `${idPath("/finance-openings", row)}/cancel`,
            idempotent: true, versioned: true, extra: { version }, fields: [reason(true)],
          }),
        });
      }
      return list;
    },
  }} />;
}

export function OpenItemsScreen() {
  const user = useSession();
  const screen = findScreen("/keuangan/open-item");
  const kinds = { receivable: "Piutang", payable: "Utang", advance: "Uang muka" };
  return <ResourceList screen={screen} config={{
    endpoint: "/open-items",
    item: "Open item",
    columns: [
      ...pairs({ docNumber: "Dokumen", partyName: "Kontak", dueDate: "Jatuh tempo" }),
      { key: "kind", label: "Jenis", render: (r: Row) => kinds[str(r, "kind") as keyof typeof kinds] ?? str(r, "kind") },
      { key: "outstandingAmount", label: "Sisa tagihan", numeric: true, render: (r: Row) => formatDecimal(str(r, "outstandingAmount") || "0.00") },
    ],
    filters: [
      { key: "kind", label: "Semua jenis", options: choices(kinds) },
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "asOfDate", label: "Per tanggal (YYYY-MM-DD)" },
    ],
  }} />;
}

export function GeneralLedgerReportScreen() {
  const user = useSession();
  const screen = findScreen("/keuangan/buku-besar");
  return <ResourceList screen={screen} config={{
    endpoint: "/reports/general-ledger",
    item: "Buku besar",
    read: (result) => {
      const payload = result as { data?: Row[] | { rows?: Row[] }; rows?: Row[] };
      const raw = Array.isArray(payload.data) ? payload.data
        : Array.isArray(payload.rows) ? payload.rows
        : (payload.data && Array.isArray(payload.data.rows)) ? payload.data.rows : [];
      return { rows: raw.map((r, i) => ({ ...r, id: r.id || `gl-${i}` })) };
    },
    columns: [
      ...pairs({ postingDate: "Tanggal", journalNumber: "Jurnal", accountCode: "Kode akun", accountName: "Nama akun", memo: "Keterangan" }),
      { key: "debit", label: "Debit", numeric: true, render: (r: Row) => formatDecimal(str(r, "debit") || "0.00") },
      { key: "credit", label: "Kredit", numeric: true, render: (r: Row) => formatDecimal(str(r, "credit") || "0.00") },
      { key: "runningBalance", label: "Saldo", numeric: true, render: (r: Row) => r.runningBalance !== undefined ? formatDecimal(str(r, "runningBalance")) : "—" },
    ],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "fromDate", label: "Dari tanggal" },
      { key: "toDate", label: "Sampai tanggal" },
    ],
    headerAction: (query) => <>
      <a className="button outline" href={`/api/reports/general-ledger/export${query.size ? `?${query}` : ""}`} download>
        <Download /> Ekspor CSV
      </a>
      <a className="button outline" href={`/api/reports/general-ledger/print${query.size ? `?${query}` : ""}`} target="_blank" rel="noopener noreferrer">
        <Printer /> Cetak
      </a>
    </>,
  }} />;
}

export function TrialBalanceReportScreen() {
  const user = useSession();
  const screen = findScreen("/keuangan/neraca-saldo");
  return <ResourceList screen={screen} config={{
    endpoint: "/reports/trial-balance",
    item: "Neraca saldo",
    read: (result) => {
      const payload = result as { data?: Row[] | { rows?: Row[] }; rows?: Row[] };
      const raw = Array.isArray(payload.data) ? payload.data
        : Array.isArray(payload.rows) ? payload.rows
        : (payload.data && Array.isArray(payload.data.rows)) ? payload.data.rows : [];
      return { rows: raw.map((r, i) => ({ ...r, id: r.id || str(r, "accountId") || `tb-${i}` })) };
    },
    columns: [
      ...pairs({ accountCode: "Kode akun", accountName: "Nama akun" }),
      { key: "rootType", label: "Kelompok", render: (r: Row) => ({ asset: "Aset", liability: "Kewajiban", equity: "Ekuitas", income: "Pendapatan", expense: "Beban" } as Record<string, string>)[str(r, "rootType")] ?? str(r, "rootType") },
      { key: "debit", label: "Debit", numeric: true, render: (r: Row) => formatDecimal(str(r, "debit") || "0.00") },
      { key: "credit", label: "Kredit", numeric: true, render: (r: Row) => formatDecimal(str(r, "credit") || "0.00") },
    ],
    filters: [
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "asOfDate", label: "Per tanggal (YYYY-MM-DD)" },
    ],
    headerAction: (query) => <>
      <a className="button outline" href={`/api/reports/trial-balance/export${query.size ? `?${query}` : ""}`} download>
        <Download /> Ekspor CSV
      </a>
      <a className="button outline" href={`/api/reports/trial-balance/print${query.size ? `?${query}` : ""}`} target="_blank" rel="noopener noreferrer">
        <Printer /> Cetak
      </a>
    </>,
  }} />;
}
