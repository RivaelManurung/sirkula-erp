"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Upload } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { parseVendorPriceListCsv } from "@/lib/distribution-labels";
import { itemOptions, loadAll, type ItemOption } from "../catalog/options";
import { priceListBody, priceListImportBody } from "./payload";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name: string };
type PriceList = { id: string; code: string; name: string; lines?: Rec[] };

export function VendorPriceListsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [vendors, setVendors] = useState<Option[]>([]);
  const [items, setItems] = useState<ItemOption[]>([]);
  const [uoms, setUoms] = useState<(Option & { code: string })[]>([]);
  const [detail, setDetail] = useState<PriceList | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [showImport, setShowImport] = useState(false);
  const [importVendorId, setImportVendorId] = useState("");
  const [importCode, setImportCode] = useState("");
  const [importName, setImportName] = useState("");
  const [importFrom, setImportFrom] = useState(() => today());
  const [csvText, setCsvText] = useState("");
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    loadAll<Option>("/parties?kind=supplier").then(setVendors).catch(() => undefined);
    loadAll<ItemOption>("/items").then(setItems).catch(() => undefined);
    api<{ data: (Option & { code: string })[] }>("/uoms").then((r) => setUoms(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/vendor-price-lists")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat daftar harga pemasok."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["purchase_orders:create", "contacts:create"]);

  async function openLines(row: Rec) {
    try {
      const res = await api<{ data: PriceList }>(`/vendor-price-lists/${encodeURIComponent(row.id)}`);
      setDetail(res.data);
      setProblem("");
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat baris daftar harga.");
    }
  }

  async function runImport() {
    const parsed = parseVendorPriceListCsv(csvText);
    if (parsed.errors.length > 0) {
      setProblem(parsed.errors.join(" "));
      return;
    }
    if (!parsed.items.length) {
      setProblem("Tidak ada baris valid untuk diimpor.");
      return;
    }
    const header = { vendorId: importVendorId || vendors[0]?.id || "", code: importCode.trim(), name: importName.trim(), effectiveFrom: importFrom };
    if (!header.vendorId || !header.code || !header.name || !header.effectiveFrom) {
      setProblem("Isi pemasok, kode, nama, dan tanggal berlaku.");
      return;
    }
    const { body, errors } = priceListImportBody(header, parsed.items, items, uoms);
    if (errors.length > 0) {
      setProblem(errors.join(" "));
      return;
    }
    try {
      const res = await api<{ data: { lines?: number; errors?: string[] } }>("/vendor-price-lists/import", {
        method: "POST",
        body: JSON.stringify(body),
      });
      if (res.data?.errors?.length) {
        setProblem(res.data.errors.join(" "));
        setRevision((x) => x + 1);
        return;
      }
      setShowImport(false);
      setCsvText("");
      setProblem("");
      setNotice(`${res.data?.lines ?? parsed.items.length} baris daftar harga pemasok berhasil diimpor.`);
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mengimpor daftar harga pemasok.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <div style={{ display: "flex", gap: 8 }}>
          <button type="button" className="button" onClick={() => setShowImport(true)}><Upload size={14} /> Impor CSV</button>
          <button type="button" className="button primary" onClick={() => setShowCreate(true)}><Plus size={15} /> Tambah Harga</button>
        </div>
      )}
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat daftar harga pemasok…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada daftar harga pemasok" description="Tambahkan harga per pemasok dengan masa berlaku dan lead time." />
        : <DataTable
            rows={rows}
            title="Daftar harga pemasok"
            columns={[
              { key: "code", label: "Kode", render: (r) => String(r.code ?? "—") },
              { key: "name", label: "Nama", render: (r) => String(r.name ?? "—") },
              { key: "vendorName", label: "Pemasok", render: (r) => String(r.vendorName ?? "—") },
              { key: "effectiveFrom", label: "Berlaku dari", render: (r) => String(r.effectiveFrom ?? "—") },
              { key: "effectiveTo", label: "Berlaku sampai", render: (r) => String(r.effectiveTo || "—") },
              { key: "active", label: "Status", render: (r) => r.active ? "Aktif" : "Nonaktif" },
              { key: "id", label: "Aksi", render: (r) => <button type="button" className="button" onClick={() => void openLines(r)}>Lihat baris</button> },
            ]}
          />}

    {detail && (
      <section style={{ marginTop: 20, borderTop: "1px solid var(--border)", paddingTop: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
          <h2 style={{ margin: 0, fontSize: 15 }}>Baris harga: {detail.code} — {detail.name}</h2>
          <button type="button" className="button" onClick={() => setDetail(null)}>Tutup</button>
        </div>
        <DataTable
          rows={detail.lines ?? []}
          title="Baris harga"
          columns={[
            { key: "itemName", label: "Barang", render: (r) => [r.sku, r.itemName].filter(Boolean).join(" — ") || "—" },
            { key: "uomCode", label: "Satuan", render: (r) => String(r.uomCode ?? "—") },
            { key: "minQty", label: "Jumlah minimum", numeric: true, render: (r) => formatQty(String(r.minQty ?? "0")) },
            { key: "unitPrice", label: "Harga satuan", numeric: true, render: (r) => formatDecimal(String(r.unitPrice ?? "0")) },
            { key: "leadTimeDays", label: "Waktu tunggu (hari)", numeric: true, render: (r) => String(r.leadTimeDays ?? 0) },
          ]}
        />
      </section>
    )}

    {showImport && (
      <section style={{ marginTop: 20, borderTop: "1px solid var(--border)", paddingTop: 16, maxWidth: 680 }}>
        <h2 style={{ marginTop: 0, fontSize: 15 }}>Impor Daftar Harga Pemasok (CSV)</h2>
        <p className="muted" style={{ fontSize: 12 }}>Format kolom: <code>sku,uomCode,minQty,unitPrice,leadTimeDays</code></p>
        <div className="form-fields" style={{ marginBottom: 12 }}>
          <label className="form-field"><span>Pemasok</span>
            <Select value={importVendorId} onChange={(e) => setImportVendorId(e.target.value)}>
              <option value="">Pilih pemasok</option>
              {vendors.map((v) => <option key={v.id} value={v.id}>{v.name}</option>)}
            </Select>
          </label>
          <label className="form-field"><span>Kode daftar harga</span>
            <input value={importCode} onChange={(e) => setImportCode(e.target.value)} />
          </label>
          <label className="form-field"><span>Nama daftar harga</span>
            <input value={importName} onChange={(e) => setImportName(e.target.value)} />
          </label>
          <label className="form-field"><span>Berlaku dari</span>
            <DateInput value={importFrom} onChange={(e) => setImportFrom(e.target.value)} />
          </label>
        </div>
        <textarea
          rows={6}
          style={{ width: "100%", fontFamily: "monospace", fontSize: 12 }}
          placeholder={"sku,uomCode,minQty,unitPrice,leadTimeDays\nBRG-001,PCS,10,25000.00,3"}
          value={csvText}
          onChange={(e) => setCsvText(e.target.value)}
        />
        <div style={{ display: "flex", gap: 8, marginTop: 10 }}>
          <button type="button" className="button primary" onClick={() => void runImport()}>Impor Sekarang</button>
          <button type="button" className="button" onClick={() => setShowImport(false)}>Batal</button>
        </div>
      </section>
    )}

    {showCreate && (
      <DocumentForm
        title="Tambah Daftar Harga Pemasok"
        submitLabel="Simpan"
        fields={[
          { name: "vendorId", label: "Pemasok", kind: "select", required: true, options: vendors.map((p) => ({ value: p.id, label: p.name })) },
          { name: "code", label: "Kode daftar harga", required: true, value: "" },
          { name: "name", label: "Nama daftar harga", required: true, value: "" },
          { name: "itemId", label: "Barang", kind: "select", required: true, options: itemOptions(items) },
          { name: "uomId", label: "Satuan", kind: "select", value: "", options: [{ value: "", label: "Satuan dasar barang" }, ...uoms.map((u) => ({ value: u.id, label: u.code ? `${u.code} — ${u.name}` : u.name }))] },
          { name: "minQty", label: "Jumlah minimum", kind: "decimal", required: true, value: "1.00" },
          { name: "unitPrice", label: "Harga satuan", kind: "decimal", required: true, value: "0.00" },
          { name: "leadTimeDays", label: "Waktu tunggu (hari)", kind: "integer", value: "0" },
          { name: "effectiveFrom", label: "Berlaku dari", kind: "date", required: true, value: today() },
          { name: "effectiveTo", label: "Berlaku sampai", kind: "date", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/vendor-price-lists", { method: "POST", body: JSON.stringify(priceListBody(v, items)) });
          setShowCreate(false);
          setNotice("Daftar harga pemasok berhasil ditambahkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
