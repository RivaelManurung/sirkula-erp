"use client";

import { PostedJournalDetail } from "./posted-journal-detail";
import { useSearchParams } from "next/navigation";

import { Download, Printer } from "lucide-react";
import { api, apiAll, has } from "@/lib/api";
import { formatDecimal, sumDecimals, isZeroDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { choices, dateColumn, field, idPath, options, pairs, q, reason, statusColumn } from "@/lib/screen-fields";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { JournalLines, journalPayload } from "./journal-lines";
import { today } from "@/lib/business-date";
import { DataTable } from "@/components/table";

function findScreen(path: string) {
  return screens.find((item) => item.path === path)!;
}

const journalStatuses = { draft: "Draft", posted: "Terposting", reversed: "Dibalik", cancelled: "Dibatalkan" };
const lineKinds: Record<string, string> = { receivable: "Piutang", payable: "Utang", advance: "Uang muka", gl: "Buku besar" };

type Line = Record<string, string | number | null | undefined> & { id?: string };

function LineTable({ lines, opening }: { lines: unknown; opening?: boolean }) {
  if (!Array.isArray(lines) || !lines.length) return <>—</>;
  const rows = (lines as Line[]).map((line, index) => ({ ...line, id: String(index) })) as (Line & { id: string })[];
  const text = (value: Line[string]) => value ? String(value) : "—";
  const money = (value: Line[string]) => formatDecimal(String(value || "0.00"));
  return <DataTable title="Baris" rows={rows} columns={[
    ...(opening ? [{ key: "kind", label: "Jenis", render: (l: Line) => lineKinds[String(l.kind)] ?? "—" }] : []),
    { key: "accountCode", label: "Akun", render: (l: Line) => [l.accountCode, l.accountName].filter(Boolean).join(" — ") || "—" },
    ...(opening ? [
      { key: "partyName", label: "Kontak", render: (l: Line) => text(l.partyName) },
      { key: "refNumber", label: "No. referensi", render: (l: Line) => text(l.refNumber) },
      { key: "dueDate", label: "Jatuh tempo", render: (l: Line) => text(l.dueDate) },
    ] : [{ key: "branchCode", label: "Cabang", render: (l: Line) => text(l.branchCode) }]),
    { key: "debit", label: "Debit", numeric: true, render: (l: Line) => money(l.debit) },
    { key: "credit", label: "Kredit", numeric: true, render: (l: Line) => money(l.credit) },
    { key: "memo", label: "Keterangan", render: (l: Line) => text(l.memo) },
  ]} />;
}

async function accountOptions() {
  const { data } = await apiAll<Row>("/accounts?isGroup=false&active=true");
  return data.map((item) => ({ value: item.id, label: `${str(item, "code")} — ${str(item, "name")}` }));
}

// Daftar jurnal tidak membawa baris, jadi total debit dihitung dari rincian tiap jurnal di halaman ini.
function withTotals(rows: Row[]) {
  return Promise.all(rows.map(async (row) => {
    try {
      const { data } = await api<{ data: { lines?: { debit: string }[] } }>(idPath("/journals", row));
      return { ...row, totalDebit: sumDecimals((data.lines ?? []).map((line) => line.debit)) };
    } catch {
      return row;
    }
  }));
}

const targetSources: Record<string, string[]> = {
  sales_invoice: ["/sales-invoices"],
  vendor_bill: ["/vendor-bills"],
  customer_receipt: ["/customer-receipts"],
  credit_note: ["/credit-notes"],
  advance: ["/customer-receipts", "/payments"],
};

// API mengirim entri buku pembantu; sisa tagihan adalah jumlah semua entri pada dokumen yang sama.
async function outstandingItems(entries: Row[]) {
  const groups = new Map<string, Row[]>();
  for (const entry of entries) {
    const key = [entry.kind, entry.targetType, entry.targetId, entry.partyId].join("|");
    groups.set(key, [...(groups.get(key) ?? []), entry]);
  }
  const paths = [...new Set(entries.flatMap((entry) => targetSources[str(entry, "targetType")] ?? []))];
  const numbers = new Map<string, string>();
  await Promise.all(paths.map(async (path) => {
    try {
      const { data } = await apiAll<Row>(path);
      for (const doc of data) if (doc.number) numbers.set(doc.id, str(doc, "number"));
    } catch {
      // Tanpa hak baca dokumen, kolomnya menampilkan jenis dokumen saja.
    }
  }));
  return [...groups].flatMap(([key, list]) => {
    const outstandingAmount = sumDecimals(list.map((entry) => str(entry, "amount")));
    if (isZeroDecimal(outstandingAmount)) return [];
    const source = list.find((entry) => entry.dueDate) ?? list[list.length - 1];
    const number = numbers.get(str(source, "targetId")) ?? (source.targetType === "finance_opening_line" ? "Saldo awal" : undefined);
    return [{ ...source, id: key, docNumber: number, outstandingAmount }];
  });
}

export function JournalsScreen() {
  const entryId = useSearchParams().get("entry");
  const user = useSession();
  const canCreate = has(user, "accounting:create");
  const canPost = has(user, "accounting:post");
  const canReverse = has(user, ["accounting:cancel", "accounting:post"]);
  const screen = findScreen("/finance/journals");
  const journalForm = async (row?: Row) => {
    const [accounts, doc] = await Promise.all([
      accountOptions(),
      row ? api<{ data: Row }>(idPath("/journals", row)).then(({ data }) => data) : undefined,
    ]);
    return {
      title: doc ? "Ubah draf jurnal" : "Buat draf jurnal umum",
      path: doc ? idPath("/journals", doc) : "/journals",
      method: doc ? "PUT" as const : "POST" as const,
      versioned: !!doc,
      extra: doc ? { version: doc.version } : undefined,
      fields: [
        ...(doc ? [] : [field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches), value: user.branches[0]?.id })]),
        field("postingDate", "Tanggal posting", { kind: "date", required: true, value: doc ? str(doc, "postingDate") : today() }),
        field("memo", "Keterangan", { kind: "textarea", value: doc ? str(doc, "memo") : "" }),
        field("lines", "Baris jurnal", { render: () => <JournalLines accounts={accounts}
          initial={Array.isArray(doc?.lines) ? doc.lines.map((line: Row) => ({
            accountId: str(line, "accountId"), branchId: str(line, "branchId"), debit: str(line, "debit"), credit: str(line, "credit"), memo: str(line, "memo"),
            partyId: str(line, "partyId"), departmentId: str(line, "departmentId"), projectId: str(line, "projectId"),
          })) : []} /> }),
      ],
      mapValues: (values: Record<string, unknown>) => ({ ...values, lines: journalPayload(values.lines, doc?.branchId ?? values.branchId) }),
    };
  };
  if (entryId) return <PostedJournalDetail id={entryId} />;
  return <ResourceList screen={screen} config={{
    endpoint: "/journals",
    item: "Jurnal",
    paged: true,
    detailEndpoint: (r) => idPath("/journals", r),
    detailTabs: (r) => [{ label: "Akuntansi", content: <LineTable lines={r.lines} /> }],
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", memo: "Keterangan" }),
      dateColumn("postingDate", "Tanggal posting"),
      { key: "totalDebit", label: "Total debit", numeric: true, render: (r: Row) => str(r, "totalDebit") ? formatDecimal(str(r, "totalDebit")) : "—" },
      statusColumn("status", "Status", journalStatuses, ["posted"], ["draft"], ["reversed", "cancelled"]),
    ],
    enrich: withTotals,
    details: [
      ...pairs({ number: "Nomor", branchName: "Cabang" }),
      dateColumn("postingDate", "Tanggal posting"),
      statusColumn("status", "Status", journalStatuses, ["posted"], ["draft"], ["reversed", "cancelled"]),
      ...pairs({ memo: "Keterangan" }),

    ],
    filters: [
      q("Cari nomor atau keterangan"),
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "status", label: "Semua status", options: choices(journalStatuses) },
    ],
    create: canCreate ? () => journalForm() : undefined,
    actions: (row) => {
      const status = str(row, "status");
      const version = row.version;
      const list = [];
      if (status === "draft" && canCreate) list.push({ label: "Ubah draf", edit: () => journalForm(row) });
      if (status === "draft" && canPost) {
        list.push({
          label: "Posting",
          edit: () => ({
            title: `Posting jurnal ${str(row, "number") || "draft"}`,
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
            title: `Balik jurnal ${str(row, "number") || "draft"}`,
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
  const screen = findScreen("/finance/journal-templates");
  return <ResourceList screen={screen} config={{
    endpoint: "/journal-templates",
    item: "Template jurnal",
    columns: pairs({ code: "Kode", name: "Nama", memo: "Keterangan" }),
    filters: [q("Cari kode atau nama")],
    create: canCreate ? async () => {
      const accounts = await accountOptions();
      return {
        title: "Tambah template jurnal",
        path: "/journal-templates",
        fields: [
          field("code", "Kode", { required: true }),
          field("name", "Nama", { required: true }),
          field("debitAccountId", "Akun debit default", { kind: "select", required: true, options: accounts }),
          field("creditAccountId", "Akun kredit default", { kind: "select", required: true, options: accounts }),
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
      edit: () => {
        // Urutan `amounts` mengikuti urutan baris template.
        const lines = (row.lines ?? []) as { side: string; accountCode?: string; accountName?: string }[];
        return {
          title: `Buat draft — ${str(row, "name")}`,
          path: `${idPath("/journal-templates", row)}/create-draft`,
          description: "Isi nominal setiap baris. Total debit dan kredit harus sama saat jurnal diposting.",
          fields: [
            field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
            field("postingDate", "Tanggal posting", { kind: "date", required: true }),
            ...lines.map((line, index) => field(`amount${index}`, `${line.side === "debit" ? "Debit" : "Kredit"} — ${line.accountCode ?? ""} ${line.accountName ?? ""}`.trim(), { kind: "decimal", required: true })),
          ],
          mapValues: (v) => ({
            branchId: v.branchId,
            postingDate: v.postingDate,
            amounts: lines.map((_, index) => v[`amount${index}`]),
          }),
        };
      },
    }] : [],
  }} />;
}

export function FinanceOpeningsScreen() {
  const user = useSession();
  const canPost = has(user, "accounting:post");
  const canCancel = has(user, "accounting:cancel");
  const screen = findScreen("/finance/opening-balances");
  return <ResourceList screen={screen} config={{
    endpoint: "/finance-openings",
    item: "Saldo awal keuangan",
    detailEndpoint: (r) => idPath("/finance-openings", r),
    columns: [
      ...pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting", notes: "Catatan" }),
      statusColumn("status", "Status", journalStatuses, ["posted"], ["draft"], ["cancelled"]),
    ],
    details: [
      ...pairs({ number: "Nomor", branchName: "Cabang", postingDate: "Tanggal posting" }),
      statusColumn("status", "Status", journalStatuses, ["posted"], ["draft"], ["cancelled"]),
      ...pairs({ notes: "Catatan" }),
      { key: "lines", label: "Baris saldo awal", render: (r: Row) => <LineTable lines={r.lines} opening /> },
    ],
    filters: [{ key: "branchId", label: "Semua cabang", options: options(user.branches) }],
    actions: (row) => {
      const status = str(row, "status");
      const version = row.version;
      const list = [];
      if (status === "draft" && canPost) {
        list.push({
          label: "Posting",
          edit: () => ({
            title: `Posting ${str(row, "number") || "draft"}`,
            path: `${idPath("/finance-openings", row)}/post`,
            idempotent: true, versioned: true, extra: { version }, fields: [],
          }),
        });
      }
      if (status === "posted" && canCancel) {
        list.push({
          label: "Batalkan",
          edit: () => ({
            title: `Batalkan ${str(row, "number") || "draft"}`,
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
  const screen = findScreen("/finance/open-items");
  const kinds = { receivable: "Piutang", payable: "Utang", advance: "Uang muka" };
  return <ResourceList screen={screen} config={{
    endpoint: "/open-items",
    item: "Open item",
    enrich: outstandingItems,
    columns: [
      ...pairs({ docNumber: "Dokumen", partyName: "Kontak", dueDate: "Jatuh tempo" }),
      { key: "kind", label: "Jenis", render: (r: Row) => kinds[str(r, "kind") as keyof typeof kinds] ?? str(r, "kind") },
      { key: "outstandingAmount", label: "Sisa", numeric: true, render: (r: Row) => formatDecimal(str(r, "outstandingAmount") || "0.00") },
    ],
    filters: [
      { key: "kind", label: "Semua jenis", options: choices(kinds), server: true },
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "asOfDate", label: "Per tanggal", server: true },
    ],
  }} />;
}

export function GeneralLedgerReportScreen() {
  const user = useSession();
  const screen = findScreen("/finance/general-ledger");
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
      { key: "accountId", label: "Akun", server: true, advanced: true, hidden: true },
      { key: "journalNumber", label: "Nomor jurnal" },
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "fromDate", label: "Dari tanggal", server: true },
      { key: "toDate", label: "Sampai tanggal", server: true },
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
  const screen = findScreen("/finance/trial-balance");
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
      { key: "branchId", label: "Semua cabang", options: options(user.branches), server: true },
      { key: "asOfDate", label: "Per tanggal", server: true },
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
