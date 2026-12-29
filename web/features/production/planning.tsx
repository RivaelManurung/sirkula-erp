"use client";

import { useState, useCallback } from "react";
import { Toast } from "@/components/toast";
import { Upload } from "lucide-react";
import { DataTable } from "@/components/table";
import { formatQty } from "@/lib/decimal";
import { DocumentForm } from "@/components/document-form";
import { str, type Edit, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { useAll } from "@/lib/use-all";
import { choices, dateColumn, field, pairs } from "@/lib/screen-fields";
import { forecastImportRows } from "./forecast-import";
import {
  amountField, decimal, entries, itemOptions, mfg, month, notes, pick, picks,
  ProductionList, qty, repeating, rowPath, status, today,
} from "./shared";

const forecasts = mfg + "/demand-forecasts";
const proposals = mfg + "/mrp/proposals";
const types = { work_order: "Perintah kerja", purchase_order: "Pesanan pembelian" };

export function ForecastsScreen() {
  const user = useSession();
  const canCreate = has(user, ["production:create", "inventory:create"]);
  const [importing, setImporting] = useState(false);
  const [preview, setPreview] = useState<{ branchId: unknown; rows: ReturnType<typeof forecastImportRows>; names: Record<string, string> }>();
  const [summary, setSummary] = useState("");
  const clearSummary = useCallback(() => setSummary(""), []);
  const [revision, setRevision] = useState(0);
  const items = useAll("/items?active=true");
  const branchField = pick("branchId", "Cabang", picks(user.branches), user.branches.length === 1 ? user.branches[0].id : "");

  async function edit(row?: Row): Promise<Edit> {
    const items = row ? [] : await itemOptions();
    return {
      title: row ? "Ubah prakiraan permintaan" : "Simpan prakiraan permintaan",
      path: forecasts, description: "Prakiraan untuk barang, cabang, dan periode yang sama akan diperbarui.",
      fields: [
        ...(!row ? [branchField, pick("itemId", "Barang", picks(items)), month("period", "Periode")] : []),
        amountField("forecastQty", "Kuantitas prakiraan", row ? str(row, "forecastQty") : ""),
        { ...notes, value: row ? str(row, "notes") : "" },
      ],
      extra: row ? { branchId: row.branchId, itemId: row.itemId, period: row.period } : undefined,
      mapValues: (values) => ({ ...values, forecastQty: decimal(values.forecastQty, "Kuantitas prakiraan") }),
    };
  }

  const columns = [
    ...pairs({ itemSku: "SKU", itemName: "Barang", period: "Periode" }), qty("forecastQty", "Kuantitas"),
    { key: "source", label: "Sumber", render: (row: Row) => row.source === "manual" ? "Manual" : row.source === "import" ? "Impor" : "—" },
  ];

  return <>
    <ProductionList key={revision} path="/production/demand-forecasts" config={{
      endpoint: forecasts, item: "prakiraan", columns, filters: [
        { key: "itemId", label: "Barang", options: picks(items ?? []) },
        { key: "period", label: "Periode", month: true },
      ],
      details: [...columns, ...pairs({ branchName: "Cabang", notes: "Catatan" }), dateColumn("updatedAt", "Diperbarui", true)],
      create: canCreate ? () => edit() : undefined,
      actions: (row) => canCreate ? [{ label: "Ubah kuantitas", edit: () => edit(row) }] : [],
      headerAction: () => canCreate ? <button type="button" className="button" onClick={() => setImporting(true)}><Upload /> Impor CSV</button> : null,
      toolbar: <Toast message={summary} onShown={clearSummary} />,
    }} />
    {importing && <DocumentForm title="Impor prakiraan permintaan" submitLabel="Pratinjau"
      description={'Gunakan kolom sku,periode,kuantitas,catatan. Contoh baris: FG,2027-01,"1.000,5",Promo Januari. Unggahan untuk barang dan periode yang sama akan memperbarui prakiraan.'}
      fields={[branchField, field("file", "Berkas CSV", { render: () => <label className="form-field"><span>Berkas CSV *</span>
        <input type="file" name="forecastFile" accept=".csv,text/csv" required onChange={(event) => {
          const form = event.currentTarget.form;
          const fileInput = event.currentTarget;
          const target = form?.elements.namedItem("file") as HTMLInputElement | null;
          if (!target) return;
          const file = fileInput.files?.[0];
          target.value = "";
          fileInput.setCustomValidity(file ? "Berkas sedang dibaca." : "");
          if (!file) return;
          file.text().then((text) => {
            if (fileInput.files?.[0] !== file) return;
            target.value = text;
            fileInput.setCustomValidity("");
          }).catch(() => {
            if (fileInput.files?.[0] === file) fileInput.setCustomValidity("Berkas CSV tidak dapat dibaca.");
          });
        }} />
        <input type="hidden" name="file" />
      </label> })]}
      onClose={() => setImporting(false)}
      onSave={async ({ file, branchId }) => {
        const items = await itemOptions();
        const rows = forecastImportRows(String(file), new Map(items.map((item) => [str(item, "sku"), item.id])));
        setPreview({ branchId, rows, names: Object.fromEntries(items.map((item) => [item.id, str(item, "sku")])) });
        setImporting(false);
      }} />}
    {preview && <DocumentForm title="Pratinjau prakiraan permintaan" submitLabel="Simpan prakiraan"
      description="Periksa kuantitas yang akan disimpan untuk setiap barang dan periode."
      fields={[field("preview", "Baris impor", { render: () => <DataTable title="Pratinjau prakiraan"
        rows={preview.rows.map((row, index) => ({ ...row, id: String(index) }))}
        columns={[
          { key: "itemId", label: "SKU", render: (row) => preview.names[row.itemId] },
          { key: "period", label: "Periode", render: (row) => row.period },
          { key: "forecastQty", label: "Kuantitas", numeric: true, render: (row) => formatQty(row.forecastQty) },
        ]} /> })]}
      onClose={() => setPreview(undefined)}
      onSave={async () => {
        const { data } = await api<{ data: { created: number; updated: number } }>(forecasts + "/import", {
          method: "POST", body: JSON.stringify({ branchId: preview.branchId, rows: preview.rows }),
        });
        setSummary(`Impor selesai. ${data.created} prakiraan baru, ${data.updated} diperbarui.`);
        setPreview(undefined);
        setRevision((value) => value + 1);
      }} />}
  </>;
}

export function MrpScreen() {
  const user = useSession();
  const canPost = has(user, "production:post");
  const columns = [
    ...pairs({ itemSku: "SKU", period: "Periode" }),
    { key: "proposalType", label: "Usulan", render: (row: Row) => types[row.proposalType as keyof typeof types] ?? "—" },
    qty("grossDemand", "Kebutuhan kotor"), qty("onHandQty", "Stok"), qty("openSupplyQty", "Pasokan terbuka"),
    qty("netQty", "Kebutuhan bersih"), status,
  ];

  async function run(): Promise<Edit> {
    const items = await itemOptions();
    return {
      title: "Jalankan MRP", label: "Hitung usulan", path: mfg + "/mrp/run",
      description: "Kosongkan permintaan eksplisit untuk memakai prakiraan pada periode yang dipilih.",
      fields: [
        pick("branchId", "Cabang", picks(user.branches), user.branches.length === 1 ? user.branches[0].id : ""),
        month("period", "Periode", today().slice(0, 7)),
        field("ignoreScrap", "Abaikan scrap BOM", { kind: "check" }),
        repeating("demands", "Permintaan eksplisit", [
          { name: "itemId", label: "Barang", options: picks(items), required: true },
          { name: "qty", label: "Kuantitas permintaan", kind: "decimal", required: true },
        ]),
      ],
      mapValues: (values) => ({ ...values, demands: entries(values.demands).map((row) => ({
        itemId: row.itemId, qty: decimal(row.qty, "Kuantitas permintaan"),
      })) }),
    };
  }

  return <ProductionList path="/production/mrp" config={{
    endpoint: proposals, item: "usulan MRP", columns,
    filters: [
      { key: "period", label: "Periode", month: true }, { key: "proposalType", label: "Jenis usulan", options: choices(types) },
      { key: "status", label: "Status", options: choices({ open: "Terbuka", converted: "Dikonversi", dismissed: "Diabaikan" }) },
    ],
    details: [...columns, ...pairs({ branchName: "Cabang" })],
    create: canPost ? run : undefined, createLabel: "Jalankan MRP",
    actions: (row) => canPost && row.status === "open" ? [{ label: "Abaikan usulan", edit: () => ({
      title: "Abaikan usulan MRP", label: "Abaikan", path: rowPath(proposals, row.id) + "/dismiss",
      description: `Usulan untuk ${str(row, "itemSku")} pada periode ${str(row, "period")} akan ditandai diabaikan.`, fields: [],
    }) }] : [],
  }} />;
}
