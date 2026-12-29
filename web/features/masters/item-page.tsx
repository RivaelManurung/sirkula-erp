"use client";

import Link from "next/link";
import { DetailLayout, DetailSection, useDetailNeighbors } from "@/components/detail-layout";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { api, has, type Named } from "@/lib/api";
import { parseIdrAmount, formatQty } from "@/lib/decimal";
import { choices, field, options } from "@/lib/screen-fields";
import { FormFields, readFormValues, type Field } from "@/components/document-form";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { CustomFieldsInput, useHasCustomFields, withCustomValues } from "@/components/custom-fields";
import { confirmDialog } from "@/lib/confirm";
import { Toast } from "@/components/toast";
import { ItemPhoto } from "@/components/item-photo";

type Item = {
  id: string; sku: string; name: string; active: boolean; baseUomId: string;
  uoms?: { uomId: string; conversionFactor: string }[];
  barcodes?: { id: string; uomId: string; uomCode?: string; barcode: string }[];
  [key: string]: unknown;
};
type Stock = { warehouseId: string; warehouseName: string; qty: string; reservedQty: string; availableQty: string; uomCode: string };

const itemTypes = { stock: "Stok", service: "Jasa" };

export function ItemPage({ id }: { id: string }) {
  const isNew = id === "new";
  const router = useRouter();
  const neighbors = useDetailNeighbors("/inventory/items", id);
  const user = useSession();
  const canEdit = has(user, "items:create");
  const hasCustom = useHasCustomFields("item");
  const [item, setItem] = useState<Item>();
  const [lists, setLists] = useState<{ uoms: Named[]; categories: Named[] }>();
  const [stock, setStock] = useState<Stock[]>();
  const [conversions, setConversions] = useState<{ uomId: string; conversionFactor: string }[]>([]);
  const [tab, setTab] = useState("rincian");
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  const load = useCallback(async () => {
    const [uoms, categories, found] = await Promise.all([
      api<{ data: Named[] | null }>("/uoms"),
      api<{ data: Named[] | null }>("/item-categories"),
      isNew ? undefined : api<{ data: Item }>(`/items/${encodeURIComponent(id)}`),
    ]);
    setLists({ uoms: uoms.data ?? [], categories: categories.data ?? [] });
    if (!found) return;
    setItem(found.data);
    setConversions((found.data.uoms ?? []).filter((uom) => uom.uomId !== found.data.baseUomId)
      .map((uom) => ({ uomId: uom.uomId, conversionFactor: formatQty(uom.conversionFactor) })));
    setRevision((current) => current + 1);
  }, [id, isNew]);

  useEffect(() => { load().catch((failure) => setError((failure as Error).message)); }, [load]);
  useEffect(() => {
    if (isNew) return;
    // Peran tanpa akses persediaan tetap bisa membuka barang, hanya tanpa saldo.
    api<{ data: Stock[] | null }>(`/inventory/balances?itemId=${encodeURIComponent(id)}`)
      .then(({ data }) => setStock(data ?? [])).catch(() => setStock(undefined));
  }, [id, isNew]);
  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  if (!lists || (!isNew && !item)) return <p className="notice" role={error ? "alert" : "status"}>{error || "Memuat barang…"}</p>;

  const value = (key: string) => (item?.[key] ?? "") as string;
  const uomOptions = options(lists.uoms);
  const select = (name: string, label: string, list: { value: string; label: string }[], extra: Partial<Field> = {}) =>
    field(name, label, { kind: "select", options: list, value: value(name), ...extra });
  const text = (name: string, label: string, extra: Partial<Field> = {}) => field(name, label, { value: value(name), ...extra });
  const check = (name: string, label: string, fallback = false) =>
    field(name, label, { kind: "check", value: item ? item[name] === true : fallback });
  const days = (name: string, label: string) => field(name, label, { kind: "integer", min: 0, value: value(name) });

  const tabs: { key: string; label: string; fields: Field[] }[] = [
    { key: "rincian", label: "Rincian", fields: [
      text("sku", "SKU", { required: true }),
      text("name", "Nama", { required: true }),
      select("itemType", "Tipe", choices(itemTypes), { required: true, value: value("itemType") || "stock" }),
      select("categoryId", "Kategori", options(lists.categories)),
      select("baseUomId", "Satuan dasar", uomOptions, { required: true }),
      check("isTemplate", "Barang template (induk varian)"),
      check("active", "Aktif", true),
      text("brand", "Merek"),
      text("manufacturer", "Pabrikan"),
      text("partNumber", "Nomor part"),
    ] },
    { key: "persediaan", label: "Persediaan", fields: [
      check("hasBatch", "Lacak batch"),
      check("hasExpiry", "Lacak kedaluwarsa (wajib batch)"),
      check("hasSerial", "Lacak nomor seri (satuan bulat)"),
      days("shelfLifeDays", "Umur simpan (hari)"),
      days("warrantyDays", "Garansi (hari)"),
      field("weight", "Berat", { kind: "decimal", value: value("weight") }),
    ] },
    { key: "pembelian", label: "Pembelian", fields: [
      select("purchaseUomId", "Satuan beli default", uomOptions),
      days("leadTimeDays", "Waktu tunggu (hari)"),
    ] },
    { key: "penjualan", label: "Penjualan", fields: [
      select("salesUomId", "Satuan jual default", uomOptions),
      days("minShelfLifeDays", "Sisa umur simpan minimum saat dikirim (hari)"),
    ] },
    { key: "pajak", label: "Pajak", fields: [text("taxCategory", "Kategori pajak")] },
    ...(hasCustom ? [{ key: "tambahan", label: "Tambahan", fields: [
      field("custom", "Isian tambahan", { render: () => <CustomFieldsInput entity="item" id={isNew ? undefined : id} disabled={!canEdit} /> }),
    ] }] : []),
  ];

  async function run(action: () => Promise<unknown>, done: string) {
    setBusy(true); setError(""); setNotice("");
    try { await action(); await load(); setNotice(done); }
    catch (failure) { setError((failure as Error).message); }
    finally { setBusy(false); }
  }

  async function save(form: HTMLFormElement) {
    setBusy(true); setError(""); setNotice("");
    try {
      const values = withCustomValues(readFormValues(form, tabs.flatMap((entry) => entry.fields)));
      if (isNew) {
        const body = Object.fromEntries(Object.entries(values).filter(([, entry]) => entry !== ""));
        const created = await api<{ data: Item }>("/items", { method: "POST", body: JSON.stringify(body) });
        setDirty(false);
        router.replace(`/inventory/items/${created.data.id}`);
        return;
      }
      delete values.sku;
      await api(`/items/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(values) });
      setDirty(false);
      await load();
      setNotice("Perubahan tersimpan.");
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const uomName = (uomId: string) => lists.uoms.find((uom) => uom.id === uomId)?.name ?? "";

  return <>
    <DetailLayout list={{ label: "Barang", href: "/inventory/items" }} title={item?.name ?? "Barang baru"}
      status={isNew || dirty ? <span className="badge warn">Belum disimpan</span>
        : <span className="badge">{item?.active ? "Aktif" : "Nonaktif"}</span>}
      identity={!isNew && item ? { entity: "item", id } : undefined}
      formTabs={{ labels: tabs.map(({ label }) => label), active: tab === "related" ? "Terkait" : tabs.find((entry) => entry.key === tab)?.label ?? "Rincian",
        onChange: (label) => setTab(label === "Terkait" ? "related" : tabs.find((entry) => entry.label === label)?.key ?? "rincian") }}
      editing={isNew} createHref={canEdit ? "/inventory/items/new" : undefined} {...neighbors}
      reload={async () => {
        if (dirty && !await confirmDialog("Buang perubahan yang belum disimpan?")) return;
        void load().then(() => { setDirty(false); setRevision((value) => value + 1); }, (error: Error) => setError(error.message));
      }}
      reports={item && has(user, "inventory:view") ? <><Link href={`/inventory/stock-card?itemId=${encodeURIComponent(id)}`}>Kartu stok</Link>
        <Link href={`/inventory/stock?itemId=${encodeURIComponent(id)}`}>Saldo stok</Link></> : undefined}
      primary={canEdit && <button type="submit" form="item-form" className="button primary" disabled={busy}>{busy ? "Memproses…" : "Simpan"}</button>}>
    {error && <p className="form-message" role="alert">{error}</p>}
    <Toast message={notice} onShown={clearNotice} />

    {/* Semua tab tetap terpasang supaya satu kali simpan membawa seluruh isian. */}
    <form id="item-form" key={revision} onChange={() => setDirty(true)}
      onInvalidCapture={(event) => setTab((event.target as HTMLElement).closest<HTMLElement>("[data-tab]")?.dataset.tab ?? "rincian")}
      onSubmit={(event) => { event.preventDefault(); void save(event.currentTarget); }}>
      <fieldset className="plain" disabled={!canEdit}>
        {tabs.map((entry) => <div key={entry.key} data-tab={entry.key} hidden={tab !== entry.key}>
          <DetailSection title={entry.label}><div className="form-fields page-fields"><FormFields fields={entry.fields.map((current) => current.name === "sku" && !isNew ? { ...current, render: () => <p><span className="muted">SKU</span><br />{item?.sku}</p> } : current)} onChange={() => setDirty(true)} /></div></DetailSection>
        </div>)}
      </fieldset>
    </form>

    {!isNew && item && tab === "rincian" && <section className="page-section">
      <h2>Foto barang</h2>
      <ItemPhoto itemId={id} name={String(item.name)} />
    </section>}

    {!isNew && item && tab === "persediaan" && <>
      <section className="page-section">
        <h2>Stok per gudang</h2>
        {stock?.length ? <table className="mini-table">
          <thead><tr><th>Gudang</th><th>Jumlah</th><th>Dipesan</th><th>Tersedia</th><th>Satuan</th></tr></thead>
          <tbody>{stock.map((row) => <tr key={row.warehouseId}>
            <td>{row.warehouseName}</td><td>{formatQty(row.qty)}</td><td>{formatQty(row.reservedQty || "0")}</td><td>{formatQty(row.availableQty || "0")}</td><td>{row.uomCode}</td>
          </tr>)}</tbody>
        </table> : <p className="muted">{stock ? "Belum ada stok." : "Saldo stok tidak tersedia."}</p>}
      </section>

      <section className="page-section">
        <h2>Konversi satuan</h2>
        <p className="muted">Berapa {uomName(item.baseUomId) || "satuan dasar"} dalam satu satuan lain.</p>
        {conversions.map((row, index) => <div className="row-inputs" key={index}>
          <Select aria-label="Satuan" value={row.uomId} disabled={!canEdit}
            onChange={(event) => setConversions(conversions.map((current, at) => at === index ? { ...current, uomId: event.target.value } : current))}>
            <option value="">Pilih satuan</option>
            {uomOptions.filter((option) => option.value !== item.baseUomId).map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
          </Select>
          <input aria-label="Faktor konversi" inputMode="decimal" value={row.conversionFactor} disabled={!canEdit}
            onChange={(event) => setConversions(conversions.map((current, at) => at === index ? { ...current, conversionFactor: event.target.value } : current))} />
          {canEdit && <button type="button" className="button icon-button" aria-label="Hapus baris" onClick={() => setConversions(conversions.filter((_, at) => at !== index))}><Trash2 /></button>}
        </div>)}
        {canEdit && <div className="inline-actions">
          <button type="button" className="button" onClick={() => setConversions([...conversions, { uomId: "", conversionFactor: "" }])}><Plus /> Tambah baris</button>
          <button type="button" className="button" disabled={busy} onClick={() => void run(() => {
            const uoms = conversions.map((row) => {
              const factor = parseIdrAmount(row.conversionFactor);
              if (!row.uomId || factor === null) throw new Error("Isi satuan dan faktor konversi di tiap baris.");
              return { uomId: row.uomId, conversionFactor: factor };
            });
            return api(`/items/${encodeURIComponent(id)}/uoms`, { method: "PUT", body: JSON.stringify({ uoms }) });
          }, "Konversi satuan tersimpan.")}>Simpan konversi</button>
        </div>}
      </section>

      <section className="page-section">
        <h2>Barcode</h2>
        {item.barcodes?.length ? <table className="mini-table">
          <thead><tr><th>Barcode</th><th>Satuan</th><th /></tr></thead>
          <tbody>{item.barcodes.map((row) => <tr key={row.id}>
            <td>{row.barcode}</td><td>{row.uomCode || uomName(row.uomId)}</td>
            <td>{canEdit && <button type="button" className="button icon-button" aria-label={`Hapus barcode ${row.barcode}`} disabled={busy}
              onClick={async () => await confirmDialog(`Hapus barcode ${row.barcode}?`, "Hapus") && void run(() => api(`/items/${encodeURIComponent(id)}/barcodes/${encodeURIComponent(row.id)}`, { method: "DELETE" }), "Barcode dihapus.")}><Trash2 /></button>}</td>
          </tr>)}</tbody>
        </table> : <p className="muted">Belum ada barcode.</p>}
        {canEdit && <form className="row-inputs" onSubmit={(event) => {
          event.preventDefault();
          const form = event.currentTarget;
          const data = new FormData(form);
          void run(() => api(`/items/${encodeURIComponent(id)}/barcodes`, { method: "POST", body: JSON.stringify({ barcode: String(data.get("barcode")).trim(), uomId: data.get("uomId") }) }).then(() => form.reset()), "Barcode ditambahkan.");
        }}>
          <input name="barcode" aria-label="Kode barcode" placeholder="Kode barcode" required />
          <Select name="uomId" aria-label="Satuan barcode" required defaultValue={item.baseUomId}>
            {uomOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
          </Select>
          <button type="submit" className="button" disabled={busy}><Plus /> Tambah</button>
        </form>}
      </section>
    </>}
    </DetailLayout>
  </>;
}
