"use client";

import { useEffect, useState, useCallback } from "react";
import { ArrowDownToLine, ArrowUpFromLine, CircleAlert, MapPin, Plus, Search, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm, type Field } from "@/components/document-form";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { parseIdrQty, formatQty } from "@/lib/decimal";
import { makeF6IdempotencyKey } from "@/lib/asset-budget-labels";
import { Toast } from "@/components/toast";

type Bin = {
  id: string; warehouseId: string; warehouseName: string; code: string; zone: string; aisle: string;
  rack: string; level: string; capacityQty: string; stockQty: string; active: boolean;
};
type Named = { id: string; name: string };
type PickPlan = { suggestions: { binId: string; binCode: string; zone: string; availableQty: string; pickQty: string }[]; shortageQty: string };

function qtyValue(raw: unknown, label: string): string {
  const qty = parseIdrQty(String(raw), 6);
  if (qty === null) throw new Error(`${label} tidak valid.`);
  return qty;
}

export function WarehouseBinsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Bin[]>();
  const [warehouses, setWarehouses] = useState<Named[]>([]);
  const [items, setItems] = useState<Named[]>([]);
  const [warehouseId, setWarehouseId] = useState("");
  const [editing, setEditing] = useState<Bin | "new" | null>(null);
  const [move, setMove] = useState<{ direction: "putaway" | "pick"; key: string } | null>(null);
  const [showSuggest, setShowSuggest] = useState(false);
  const [plan, setPlan] = useState<PickPlan | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Named[] }>("/warehouses").then((r) => setWarehouses(r.data ?? [])).catch(() => undefined);
    api<{ data: Named[] }>("/items?limit=200").then((r) => setItems(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Bin[] }>(`/warehouse-bins${warehouseId ? `?warehouseId=${encodeURIComponent(warehouseId)}` : ""}`)
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: Error) => { setRows([]); setProblem(e.message); });
  }, [revision, warehouseId]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canWrite = has(user, "inventory:create");
  const whOptions = warehouses.map((w) => ({ value: w.id, label: w.name }));
  const itemOptions = items.map((i) => ({ value: i.id, label: i.name }));
  const binOptions = (rows ?? []).filter((b) => b.active).map((b) => ({ value: b.id, label: `${b.code} · ${b.warehouseName}` }));
  const done = (message: string) => { setEditing(null); setMove(null); setNotice(message); setRevision((x) => x + 1); };

  const bin = editing === "new" ? null : editing;
  const binFields: Field[] = [
    ...(bin ? [] : [{ name: "warehouseId", label: "Gudang", kind: "select" as const, required: true, options: whOptions }]),
    { name: "code", label: "Kode bin", required: true, value: bin?.code },
    { name: "zone", label: "Zona", value: bin?.zone },
    { name: "aisle", label: "Lorong", value: bin?.aisle },
    { name: "rack", label: "Rak", value: bin?.rack },
    { name: "level", label: "Tingkat", value: bin?.level },
    { name: "capacityQty", label: "Kapasitas (0 = tanpa batas)", value: bin ? formatQty(bin.capacityQty) : "0" },
    { name: "active", label: "Aktif", kind: "check", value: bin?.active ?? true },
  ];

  return <>
    <PageHeader title={screen.title}>
      <button type="button" className="button" onClick={() => setShowSuggest(true)}><Search size={15} /> Saran lokasi ambil</button>
      {canWrite && <>
        <button type="button" className="button" onClick={() => setMove({ direction: "putaway", key: makeF6IdempotencyKey("bin-putaway") })}><ArrowDownToLine size={15} /> Simpan ke rak</button>
        <button type="button" className="button" onClick={() => setMove({ direction: "pick", key: makeF6IdempotencyKey("bin-pick") })}><ArrowUpFromLine size={15} /> Ambil</button>
        <button type="button" className="button primary" onClick={() => setEditing("new")}><Plus size={15} /> Tambah bin</button>
      </>}
    </PageHeader>
    <div className="filters">
      <Select aria-label="Gudang" value={warehouseId} onChange={(e) => setWarehouseId(e.target.value)}>
        <option value="">Semua gudang</option>
        {warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
      </Select>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat lokasi bin…" />
      : rows.length === 0 ? <EmptyState icon={MapPin} title="Belum ada lokasi bin/rak" description="Definisikan lokasi untuk putaway dan pengambilan barang." />
      : <DataTable rows={rows} title="Lokasi bin / rak" columns={[
        { key: "code", label: "Kode", render: (r) => r.code },
        { key: "warehouseName", label: "Gudang", render: (r) => r.warehouseName },
        { key: "zone", label: "Zona", render: (r) => r.zone || "—" },
        { key: "aisle", label: "Lorong", render: (r) => r.aisle || "—" },
        { key: "rack", label: "Rak", render: (r) => r.rack || "—" },
        { key: "level", label: "Tingkat", render: (r) => r.level || "—" },
        { key: "stockQty", label: "Isi", numeric: true, render: (r) => formatQty(r.stockQty) },
        { key: "capacityQty", label: "Kapasitas", numeric: true, render: (r) => formatQty(r.capacityQty) },
        { key: "active", label: "Status", render: (r) => r.active ? <Status tone="good">Aktif</Status> : <Status tone="bad">Nonaktif</Status> },
        { key: "actions", label: "Aksi", render: (r) => canWrite ? <button type="button" className="button" onClick={() => setEditing(r)}>Ubah</button> : "—" },
      ]} />}

    {plan && <>
      {plan.shortageQty !== "0.000000" && <p className="notice" role="status">Isi bin kurang {formatQty(plan.shortageQty)}.</p>}
      <DataTable rows={plan.suggestions.map((s) => ({ ...s, id: s.binId }))} title="Saran lokasi ambil" columns={[
        { key: "binCode", label: "Kode bin", render: (r) => r.binCode },
        { key: "zone", label: "Zona", render: (r) => r.zone || "—" },
        { key: "availableQty", label: "Tersedia", numeric: true, render: (r) => formatQty(r.availableQty) },
        { key: "pickQty", label: "Ambil", numeric: true, render: (r) => formatQty(r.pickQty) },
      ]} />
    </>}

    {editing && <DocumentForm
      title={bin ? `Ubah bin ${bin.code}` : "Tambah lokasi bin"}
      fields={binFields}
      onClose={() => setEditing(null)}
      onSave={async (values) => {
        const body = { ...values, capacityQty: qtyValue(values.capacityQty || "0", "Kapasitas") };
        await api(bin ? `/warehouse-bins/${encodeURIComponent(bin.id)}` : "/warehouse-bins", { method: bin ? "PUT" : "POST", body: JSON.stringify(body) });
        done("Lokasi bin disimpan.");
      }}
    />}

    {move && <DocumentForm
      title={move.direction === "putaway" ? "Simpan barang ke rak" : "Ambil dari bin"}
      description="Hanya mengubah penempatan di bin; stok gudang tidak berubah."
      fields={[
        { name: "binId", label: "Lokasi bin", kind: "select", required: true, options: binOptions },
        { name: "itemId", label: "Barang", kind: "select", required: true, options: itemOptions },
        { name: "qty", label: "Kuantitas (satuan dasar)", required: true },
        { name: "reference", label: "Referensi (opsional)" },
      ]}
      onClose={() => setMove(null)}
      onSave={async (values) => {
        await api(`/warehouse-bins/${move.direction}`, {
          method: "POST",
          headers: { "Idempotency-Key": move.key },
          body: JSON.stringify({ ...values, qty: qtyValue(values.qty, "Kuantitas") }),
        });
        done(move.direction === "putaway" ? "Penyimpanan ke rak dicatat." : "Pengambilan dicatat.");
      }}
    />}

    {showSuggest && <DocumentForm
      title="Saran lokasi ambil"
      submitLabel="Cari"
      fields={[
        { name: "warehouseId", label: "Gudang", kind: "select", required: true, options: whOptions },
        { name: "itemId", label: "Barang", kind: "select", required: true, options: itemOptions },
        { name: "qty", label: "Jumlah dibutuhkan", required: true, value: "1" },
      ]}
      onClose={() => setShowSuggest(false)}
      onSave={async (values) => {
        const query = new URLSearchParams({ warehouseId: String(values.warehouseId), itemId: String(values.itemId), qty: qtyValue(values.qty, "Kuantitas") });
        const result = await api<{ data: PickPlan }>(`/warehouse-bins/suggest-pick?${query.toString()}`);
        setPlan(result.data);
        setShowSuggest(false);
      }}
    />}
  </>;
}
