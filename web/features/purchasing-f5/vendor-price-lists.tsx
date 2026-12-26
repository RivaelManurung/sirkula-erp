"use client";

import { useEffect, useState } from "react";
import { CircleAlert, Plus, ShieldAlert, Upload } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { Select } from "@/components/select";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { parseVendorPriceListCsv } from "@/lib/f5";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name: string };

export function VendorPriceListsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [vendors, setVendors] = useState<Option[]>([]);
  const [items, setItems] = useState<Option[]>([]);
  const [uoms, setUoms] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [showImport, setShowImport] = useState(false);
  const [importVendorId, setImportVendorId] = useState("");
  const [csvText, setCsvText] = useState("");
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/parties?kind=supplier").then((r) => setVendors(r.data ?? [])).catch(() => undefined);
    api<{ data: Option[] }>("/items").then((r) => setItems(r.data ?? [])).catch(() => undefined);
    api<{ data: Option[] }>("/uoms").then((r) => setUoms(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/vendor-price-lists")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat daftar harga pemasok."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["purchase_orders:create", "contacts:create"]);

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
    try {
      await api("/vendor-price-lists/import", {
        method: "POST",
        body: JSON.stringify({
          vendorId: importVendorId || vendors[0]?.id,
          items: parsed.items,
        }),
      });
      setShowImport(false);
      setCsvText("");
      setProblem("");
      setNotice(`${parsed.items.length} baris daftar harga pemasok berhasil diimpor.`);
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
    {notice && <p className="notice" role="status">{notice}</p>}

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat daftar harga pemasok…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada daftar harga pemasok" description="Tambahkan harga per pemasok dengan masa berlaku dan lead time." />
        : <DataTable
            rows={rows}
            title="Daftar harga pemasok"
            columns={[
              { key: "vendorName", label: "Pemasok", render: (r) => String(r.vendorName ?? "—") },
              { key: "itemName", label: "Barang", render: (r) => String(r.itemName ?? r.sku ?? "—") },
              { key: "uomCode", label: "Satuan", render: (r) => String(r.uomCode ?? r.uomName ?? "—") },
              { key: "minQty", label: "Min qty", numeric: true, render: (r) => formatDecimal(String(r.minQty ?? "1")) },
              { key: "unitPrice", label: "Harga satuan", numeric: true, render: (r) => formatDecimal(String(r.unitPrice ?? "0")) },
              { key: "leadTimeDays", label: "Lead time (hari)", numeric: true, render: (r) => String(r.leadTimeDays ?? 0) },
              { key: "effectiveFrom", label: "Berlaku dari", render: (r) => String(r.effectiveFrom ?? "—") },
              { key: "effectiveTo", label: "Berlaku sampai", render: (r) => String(r.effectiveTo ?? "—") },
            ]}
          />}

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
          { name: "vendorId", label: "Pemasok", kind: "select", required: true, value: vendors[0]?.id ?? "", options: vendors.map((p) => ({ value: p.id, label: p.name })) },
          { name: "itemId", label: "Barang", kind: "select", required: true, value: items[0]?.id ?? "", options: items.map((i) => ({ value: i.id, label: i.code ? `${i.code} — ${i.name}` : i.name })) },
          { name: "uomId", label: "Satuan", kind: "select", value: uoms[0]?.id ?? "", options: uoms.map((u) => ({ value: u.id, label: u.code ? `${u.code} — ${u.name}` : u.name })) },
          { name: "minQty", label: "Min qty", kind: "decimal", required: true, value: "1.00" },
          { name: "unitPrice", label: "Harga satuan", kind: "decimal", required: true, value: "0.00" },
          { name: "leadTimeDays", label: "Lead time (hari)", kind: "integer", value: "0" },
          { name: "effectiveFrom", label: "Berlaku dari", kind: "date", required: true, value: new Date().toISOString().slice(0, 10) },
          { name: "effectiveTo", label: "Berlaku sampai", kind: "date", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/vendor-price-lists", {
            method: "POST",
            body: JSON.stringify({
              vendorId: v.vendorId,
              itemId: v.itemId,
              uomId: v.uomId || undefined,
              minQty: v.minQty,
              unitPrice: v.unitPrice,
              leadTimeDays: parseInt(String(v.leadTimeDays ?? "0"), 10),
              effectiveFrom: v.effectiveFrom,
              effectiveTo: v.effectiveTo || undefined,
            }),
          });
          setShowCreate(false);
          setNotice("Daftar harga pemasok berhasil ditambahkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
