"use client";

import { ActionMenu } from "@/components/action-menu";
import { Dialog } from "@/components/dialog";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { DetailLayout, DetailSection } from "@/components/detail-layout";
import { useEffect, useState, useCallback } from "react";
import { ArrowLeftRight, Calculator, CircleAlert, History, Landmark, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { DocumentForm, type Field } from "@/components/document-form";
import { ExportButton } from "@/components/export-button";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, has } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { assetMethodLabels, assetStatusLabels, fiscalGroupLabels, makeF6IdempotencyKey } from "@/lib/asset-budget-labels";
import { screens } from "@/lib/navigation";
import { accountOptions, type Account } from "./shared";
import { Toast } from "@/components/toast";

type Asset = {
  id: string;
  code: string;
  name: string;
  categoryId: string;
  categoryName: string;
  branchId: string;
  branchName: string;
  departmentId: string;
  departmentName: string;
  location: string;
  custodianName: string;
  acquisitionDate: string;
  acquisitionCost: string;
  residualValue: string;
  usefulLifeMonths: number;
  method: string;
  fiscalGroup: string;
  fiscalMethod: string;
  status: string;
  accumulatedDepreciation: string;
  accumulatedFiscalDepreciation: string;
  bookValue: string;
  notes: string;
  version: number;
};
type Category = { id: string; code: string; name: string; active: boolean };
type Named = { id: string; code: string; name: string; active?: boolean; branchId?: string };
type Source = { id: string; number: string | null; branchId: string; status: string; vendorBillNo?: string; memo?: string | null };
type FiscalGroup = { fiscalGroup: string; usefulLifeYears: number; straightLineRate: string; decliningRate: string; verified: boolean };
type HistoryRow = { id: string; period: string; book: string; postingDate: string; amount: string; accumulatedAfter: string; bookValueAfter: string };
type Open =
  | { kind: "edit"; asset?: Asset }
  | { kind: "run" }
  | { kind: "capitalize" | "transfer" | "dispose"; asset: Asset; key: string };

const toOptions = (labels: Record<string, string>) => Object.entries(labels).map(([value, label]) => ({ value, label }));
const named = (items: Named[]) => items.filter((i) => i.active !== false).map((i) => ({ value: i.id, label: i.name }));

export function FixedAssetsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [revision, setRevision] = useState(0);
  const documentId = useSearchParams().get("document");
  const [selected, setSelected] = useState<{ id: string; data?: Asset; error?: string }>();
  useEffect(() => {
    if (!documentId) return;
    const controller = new AbortController();
    api<{ data: Asset }>(`/fixed-assets/${encodeURIComponent(documentId)}`, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setSelected({ id: documentId, data }); })
      .catch((error: Error) => { if (!controller.signal.aborted) setSelected({ id: documentId, error: error.message }); });
    return () => controller.abort();
  }, [documentId, revision]);
  const [rows, setRows] = useState<Asset[]>();
  const [categories, setCategories] = useState<Category[]>([]);
  const [departments, setDepartments] = useState<Named[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [banks, setBanks] = useState<Named[]>([]);
  const [bills, setBills] = useState<Source[]>([]);
  const [journals, setJournals] = useState<Source[]>([]);
  const [fiscalGroups, setFiscalGroups] = useState<FiscalGroup[]>([]);
  const [open, setOpen] = useState<Open | null>(null);
  const [history, setHistory] = useState<{ asset: Asset; rows: HistoryRow[] } | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  useEffect(() => {
    // Daftar pendukung boleh gagal (mis. tanpa hak lihat tagihan); form tetap terbuka.
    const load = <T,>(url: string, set: (data: T[]) => void) =>
      api<{ data: T[] | null }>(url).then((r) => set(r.data ?? [])).catch(() => undefined);
    load<Category>("/asset-categories", setCategories);
    load<Named>("/dimensions?kind=department", setDepartments);
    load<Account>("/accounts", setAccounts);
    load<Named>("/bank-accounts", setBanks);
    load<Source>("/vendor-bills?limit=200", setBills);
    load<Source>("/journals?status=posted&limit=200", setJournals);
    load<FiscalGroup>("/fixed-assets/fiscal-groups", setFiscalGroups);
  }, []);

  useEffect(() => {
    api<{ data: Asset[] }>("/fixed-assets")
      .then((r) => { setRows(r.data); setProblem(""); })
      .catch((e: Error) => { setRows([]); setProblem(e.message); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "accounting:create");
  const canPost = has(user, "accounting:post");
  const branchOptions = user.branches.map((b) => ({ value: b.id, label: b.name }));
  const departmentOptions = named(departments);

  function done(message: string) {
    setOpen(null);
    setNotice(message);
    setRevision((x) => x + 1);
  }

  async function openHistory(asset: Asset) {
    try {
      const res = await api<{ data: HistoryRow[] }>(`/fixed-assets/${encodeURIComponent(asset.id)}/depreciation`);
      setHistory({ asset, rows: res.data ?? [] });
      setProblem("");
    } catch (e) {
      setProblem((e as Error).message);
    }
  }

  function act(asset: Asset, action: string, key: string, body: Record<string, unknown>) {
    return api(`/fixed-assets/${encodeURIComponent(asset.id)}/${action}`, {
      method: "POST",
      headers: { "Idempotency-Key": key },
      body: JSON.stringify({ version: asset.version, ...body }),
    });
  }

  function form() {
    if (!open) return null;
    const close = () => setOpen(null);
    const reload = () => { setOpen(null); setRevision((x) => x + 1); };

    if (open.kind === "edit") {
      const a = open.asset;
      const fields: Field[] = [
        { name: "code", label: "Kode aset", required: true, value: a?.code },
        { name: "name", label: "Nama aset", required: true, value: a?.name },
        { name: "categoryId", label: "Kategori", kind: "select", required: true, value: a?.categoryId,
          options: categories.filter((c) => c.active || c.id === a?.categoryId).map((c) => ({ value: c.id, label: `${c.code} · ${c.name}` })) },
        { name: "branchId", label: "Cabang", kind: "select", required: true, value: a?.branchId, options: branchOptions },
        { name: "departmentId", label: "Departemen", kind: "select", value: a?.departmentId, options: departmentOptions },
        { name: "location", label: "Lokasi fisik", value: a?.location },
        { name: "custodianName", label: "Penanggung jawab", value: a?.custodianName },
        { name: "acquisitionDate", label: "Tanggal perolehan", kind: "date", required: true, value: a?.acquisitionDate },
        { name: "acquisitionCost", label: "Nilai perolehan", kind: "decimal", required: true, value: a?.acquisitionCost },
        { name: "residualValue", label: "Nilai residu", kind: "decimal", value: a?.residualValue },
        { name: "usefulLifeMonths", label: "Umur manfaat (bulan)", kind: "integer", min: 0, max: 1200, value: a?.usefulLifeMonths, hint: "Kosong = ikut kategori" },
        { name: "method", label: "Metode komersial", kind: "select", value: a?.method, options: toOptions(assetMethodLabels), hint: "Kosong = ikut kategori" },
        { name: "fiscalGroup", label: "Kelompok fiskal", kind: "select", value: a?.fiscalGroup, options: toOptions(fiscalGroupLabels), hint: "Kosong = ikut kategori" },
        { name: "fiscalMethod", label: "Metode fiskal", kind: "select", value: a?.fiscalMethod ?? "straight_line", options: toOptions(assetMethodLabels) },
        { name: "notes", label: "Catatan", kind: "textarea", value: a?.notes },
      ];
      return <DocumentForm title={a ? `Ubah Aset ${a.code}` : "Tambah Aset Tetap"} fields={fields} submitLabel="Simpan"
        description={a && a.status !== "draft" ? "Aset sudah dikapitalisasi: hanya kode, nama, dan catatan yang dapat diubah." : undefined}
        onClose={close} onReload={reload}
        onSave={async (values) => {
          await api(a ? `/fixed-assets/${encodeURIComponent(a.id)}` : "/fixed-assets", {
            method: a ? "PUT" : "POST",
            body: JSON.stringify({ ...values, version: a?.version }),
          });
          done("Aset tetap disimpan.");
        }} />;
    }

    if (open.kind === "run") {
      return <DocumentForm title="Jalankan Penyusutan" submitLabel="Jalankan" onClose={close}
        description="Setiap aset hanya disusutkan sekali per periode dan buku. Bulan yang terlewat ikut dihitung."
        fields={[
          { name: "branchId", label: "Cabang", kind: "select", required: true, options: branchOptions },
          { name: "postingDate", label: "Tanggal posting", kind: "date", required: true, hint: "Periode mengikuti bulan tanggal ini" },
          { name: "book", label: "Buku", kind: "select", required: true, value: "commercial", options: [
            { value: "commercial", label: "Komersial (posting jurnal)" },
            { value: "fiscal", label: "Fiskal (jadwal terpisah)" },
          ] },
        ]}
        onSave={async (values) => {
          const res = await api<{ data: { processed: number; skipped: number; totalAmount: string } }>("/fixed-assets/depreciation/run", {
            method: "POST",
            body: JSON.stringify({ ...values, period: String(values.postingDate).slice(0, 7) }),
          });
          done(`${res.data.processed} aset disusutkan, ${res.data.skipped} dilewati. Total ${formatDecimal(res.data.totalAmount)}.`);
        }} />;
    }

    const { asset, key } = open;
    if (open.kind === "capitalize") {
      const sources = [
        { value: "direct", label: "Langsung (tanpa dokumen)" },
        ...bills.filter((b) => b.branchId === asset.branchId && b.number && b.status !== "draft" && b.status !== "cancelled")
          .map((b) => ({ value: `vendor_bill:${b.id}`, label: `Tagihan ${b.number}${b.vendorBillNo ? ` · ${b.vendorBillNo}` : ""}` })),
        ...journals.filter((j) => j.branchId === asset.branchId && j.number)
          .map((j) => ({ value: `journal:${j.id}`, label: `Jurnal ${j.number}${j.memo ? ` · ${j.memo}` : ""}` })),
      ];
      return <DocumentForm title={`Kapitalisasi ${asset.name}`} submitLabel="Posting Kapitalisasi" onClose={close} onReload={reload}
        description={`Jurnal: debit akun aset tetap, kredit akun lawan sebesar ${formatDecimal(asset.acquisitionCost)}.`}
        fields={[
          { name: "postingDate", label: "Tanggal posting", kind: "date", required: true },
          { name: "source", label: "Sumber", kind: "select", required: true, value: "direct", options: sources },
          { name: "offsetAccountId", label: "Akun lawan", kind: "select", required: true, hint: "Akun yang didebit dokumen sumber",
            options: accountOptions(accounts, (a) => !["receivable", "payable", "advance_customer", "advance_supplier", "stock", "fixed_asset", "accumulated_depreciation"].includes(a.accountType)) },
        ]}
        onSave={async ({ source, ...values }) => {
          const [sourceType, sourceId] = String(source).split(":");
          await act(asset, "capitalize", key, { ...values, sourceType, sourceId });
          done("Aset dikapitalisasi.");
        }} />;
    }

    if (open.kind === "transfer") {
      return <DocumentForm title={`Transfer ${asset.name}`} submitLabel="Posting Transfer" onClose={close} onReload={reload}
        fields={[
          { name: "transferDate", label: "Tanggal transfer", kind: "date", required: true },
          { name: "toBranchId", label: "Cabang tujuan", kind: "select", required: true, value: asset.branchId, options: branchOptions },
          { name: "toDepartmentId", label: "Departemen tujuan", kind: "select", value: asset.departmentId, options: departmentOptions },
          { name: "toLocation", label: "Lokasi tujuan", value: asset.location },
          { name: "toCustodianName", label: "Penanggung jawab tujuan", value: asset.custodianName },
          { name: "reason", label: "Alasan", kind: "textarea", required: true },
        ]}
        onSave={async (values) => {
          await act(asset, "transfer", key, values);
          done("Aset dipindahkan.");
        }} />;
    }

    return <DocumentForm title={`Lepas ${asset.name}`} submitLabel="Posting Pelepasan" onClose={close} onReload={reload}
      description={`Nilai buku saat ini ${formatDecimal(asset.bookValue)}. Selisih dengan hasil penjualan dicatat sebagai laba atau rugi.`}
      fields={[
        { name: "disposalDate", label: "Tanggal pelepasan", kind: "date", required: true },
        { name: "disposalType", label: "Jenis", kind: "select", required: true, value: "sale", options: [
          { value: "sale", label: "Dijual" },
          { value: "scrap", label: "Dibuang / afkir" },
        ] },
        { name: "proceedsAmount", label: "Hasil penjualan", kind: "decimal", hint: "Kosongkan bila dibuang" },
        { name: "bankAccountId", label: "Rekening penerima", kind: "select", hint: "Wajib bila dijual",
          options: named(banks.filter((b) => b.branchId === asset.branchId)) },
        { name: "gainLossAccountId", label: "Akun laba/rugi pelepasan", kind: "select",
          options: accountOptions(accounts, (a) => a.rootType === "income" || a.rootType === "expense") },
        { name: "reason", label: "Alasan", kind: "textarea", required: true },
      ]}
      onSave={async (values) => {
        await act(asset, "dispose", key, values);
        done("Aset dilepas.");
      }} />;
  }

  const historyDialog = history && <Dialog size="full" title={`Riwayat Penyusutan · ${history.asset.name}`} description="Jadwal penyusutan per buku." onClose={() => setHistory(null)}>
      {history.rows.length === 0
        ? <EmptyState icon={History} title="Belum ada penyusutan" />
        : <DataTable listTools
            rows={history.rows}
            title="Jadwal Penyusutan"
            columns={[
              { key: "period", label: "Periode", render: (r) => r.period },
              { key: "book", label: "Buku", render: (r) => r.book === "fiscal" ? "Fiskal" : "Komersial" },
              { key: "amount", label: "Beban Susut", numeric: true, render: (r) => formatDecimal(r.amount) },
              { key: "accumulatedAfter", label: "Akumulasi", numeric: true, render: (r) => formatDecimal(r.accumulatedAfter) },
              { key: "bookValueAfter", label: "Nilai Buku", numeric: true, render: (r) => formatDecimal(r.bookValueAfter) },
            ]}
          />}
    </Dialog>;
  if (documentId) {
    const result = selected?.id === documentId ? selected : undefined;
    const asset = result?.data;
    if (!asset) return <><PageHeader title={screen.title}><Link className="button" href={path}>Kembali</Link></PageHeader>
      <p className="notice" role={result?.error ? "alert" : "status"}>{result?.error || "Memuat aset…"}</p></>;
    const status = assetStatusLabels[asset.status] ?? { label: asset.status };
    return <>
      <DetailLayout list={{ label: screen.title, href: path }} title={asset.name}
        identity={{ entity: "fixed_asset", id: asset.id, branchId: asset.branchId }}
        status={<Status tone={status.tone}>{status.label}</Status>}
        reload={() => setRevision((value) => value + 1)}
        actions={[
          <button key="history" type="button" onClick={() => void openHistory(asset)}>Riwayat penyusutan</button>,
          canPost && asset.status === "draft" && <button key="capitalize" type="button"
            onClick={() => setOpen({ kind: "capitalize", asset, key: makeF6IdempotencyKey("asset-cap") })}>Kapitalisasi</button>,
          canPost && asset.status === "active" && <button key="transfer" type="button"
            onClick={() => setOpen({ kind: "transfer", asset, key: makeF6IdempotencyKey("asset-transfer") })}>Transfer</button>,
          canPost && asset.status === "active" && <button key="dispose" type="button"
            onClick={() => setOpen({ kind: "dispose", asset, key: makeF6IdempotencyKey("asset-dispose") })}>Lepas</button>,
        ]}
        primary={canCreate && asset.status !== "disposed" && <button className="button primary" type="button" onClick={() => setOpen({ kind: "edit", asset })}>Ubah</button>}>
        {problem && <p className="form-message" role="alert">{problem}</p>}
        <Toast message={notice} onShown={clearNotice} />
        <DetailSection title="Identitas aset"><dl className="detail-grid">
          <div><dt>Kode</dt><dd>{asset.code}</dd></div><div><dt>Kategori</dt><dd>{asset.categoryName || "—"}</dd></div>
          <div><dt>Cabang</dt><dd>{asset.branchName || "—"}</dd></div><div><dt>Lokasi</dt><dd>{asset.location || "—"}</dd></div>
          <div><dt>Penanggung jawab</dt><dd>{asset.custodianName || "—"}</dd></div><div><dt>Departemen</dt><dd>{asset.departmentName || "—"}</dd></div>
        </dl></DetailSection>
        <DetailSection title="Perolehan dan penyusutan"><dl className="detail-grid">
          <div><dt>Tanggal perolehan</dt><dd>{showDate(asset.acquisitionDate)}</dd></div><div><dt>Nilai perolehan</dt><dd>{formatDecimal(asset.acquisitionCost)}</dd></div>
          <div><dt>Akumulasi susut</dt><dd>{formatDecimal(asset.accumulatedDepreciation)}</dd></div><div><dt>Nilai buku</dt><dd>{formatDecimal(asset.bookValue)}</dd></div>
        </dl></DetailSection>
      </DetailLayout>
      {form()}
      {historyDialog}
    </>;
  }
  return <>
    <PageHeader title={screen.title}>
      <ExportButton entity="fixed_assets" />
      {canPost && <button type="button" className="button" onClick={() => setOpen({ kind: "run" })}><Calculator size={15} /> Jalankan Penyusutan</button>}
      {canCreate && <button type="button" className="button primary" onClick={() => setOpen({ kind: "edit" })}><Plus size={15} /> Tambah Aset</button>}
    </PageHeader>

    {fiscalGroups.some((g) => !g.verified) && <p className="notice" role="status">
      Parameter penyusutan fiskal (PMK 72/2023) <strong>belum diverifikasi</strong>. Periksa sebelum pelaporan SPT.
    </p>}
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat aset tetap…" />
      : rows.length === 0 ? <EmptyState icon={Landmark} title="Belum ada aset tetap" description="Daftarkan aset untuk dikapitalisasi, disusutkan, dipindahkan, atau dilepas." />
        : <DataTable
            rows={rows.map((asset) => ({
              ...asset,
              currentAcquisitionCost: asset.status === "disposed" ? "0" : asset.acquisitionCost,
              currentAccumulatedDepreciation: asset.status === "disposed" ? "0" : asset.accumulatedDepreciation,
              currentBookValue: asset.status === "disposed" ? "0" : asset.bookValue,
            }))}
            title="Register Aset Tetap"
            columns={[
              { key: "code", label: "Kode", render: (r) => <Link className="cell-action" href={`${path}?document=${encodeURIComponent(r.id)}`}>{r.code}</Link> },
              { key: "name", label: "Nama Aset", render: (r) => r.name },
              { key: "categoryName", label: "Kategori", render: (r) => r.categoryName },
              { key: "branchName", label: "Cabang", render: (r) => r.branchName },
              { key: "location", label: "Lokasi", render: (r) => r.location || "—" },
              { key: "custodianName", label: "Penanggung Jawab", render: (r) => r.custodianName || "—" },
              { key: "currentAcquisitionCost", label: "Nilai Perolehan", numeric: true, sum: true, render: (r) => formatDecimal(r.acquisitionCost) },
              { key: "currentAccumulatedDepreciation", label: "Akumulasi Susut", numeric: true, sum: true, render: (r) => formatDecimal(r.accumulatedDepreciation) },
              { key: "currentBookValue", label: "Nilai Buku", numeric: true, sum: true, render: (r) => formatDecimal(r.bookValue) },
              { key: "status", label: "Status", render: (r) => {
                const status = assetStatusLabels[r.status] ?? { label: r.status };
                return <Status tone={status.tone}>{status.label}</Status>;
              } },
              { key: "actions", label: "Aksi", render: (r) => <ActionMenu label="Aksi aset">
                <button type="button" className="button" onClick={() => openHistory(r)}><History size={14} /> Susut</button>
                {canCreate && r.status !== "disposed" && <button type="button" className="button" onClick={() => setOpen({ kind: "edit", asset: r })}>Ubah</button>}
                {canPost && r.status === "draft" && <button type="button" className="button"
                  onClick={() => setOpen({ kind: "capitalize", asset: r, key: makeF6IdempotencyKey("asset-cap") })}>Kapitalisasi</button>}
                {canPost && r.status === "active" && <>
                  <button type="button" className="button" onClick={() => setOpen({ kind: "transfer", asset: r, key: makeF6IdempotencyKey("asset-transfer") })}>
                    <ArrowLeftRight size={14} /> Transfer
                  </button>
                  <button type="button" className="button" onClick={() => setOpen({ kind: "dispose", asset: r, key: makeF6IdempotencyKey("asset-dispose") })}>
                    <Trash2 size={14} /> Lepas
                  </button>
                </>}
              </ActionMenu> },
            ]}
          />}

    {fiscalGroups.length > 0 && <DataTable
      rows={fiscalGroups.map((g) => ({ ...g, id: g.fiscalGroup }))}
      title="Kelompok Penyusutan Fiskal"
      compact
      columns={[
        { key: "fiscalGroup", label: "Kelompok Fiskal", render: (r) => fiscalGroupLabels[r.fiscalGroup] ?? r.fiscalGroup },
        { key: "usefulLifeYears", label: "Masa Manfaat (th)", numeric: true, render: (r) => r.usefulLifeYears },
        { key: "straightLineRate", label: "Garis Lurus (%)", numeric: true, render: (r) => formatQty(r.straightLineRate) },
        { key: "decliningRate", label: "Saldo Menurun (%)", numeric: true, render: (r) => formatQty(r.decliningRate) },
        { key: "verified", label: "Status", render: (r) => r.verified ? <Status tone="good">Terverifikasi</Status> : <Status tone="warn">Belum diverifikasi</Status> },
      ]}
    />}

    {form()}

    {historyDialog}

  </>;
}
