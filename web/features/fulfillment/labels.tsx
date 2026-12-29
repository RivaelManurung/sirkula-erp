"use client";

import { useEffect, useState } from "react";
import { Printer, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/table";
import { Select } from "@/components/select";
import { api } from "@/lib/api";
import { loadAll } from "../catalog/options";
import { screens } from "@/lib/navigation";

type Option = { id: string; code?: string; sku?: string; name: string };

export function BarcodeLabelsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const [items, setItems] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<Option[]>([]);
  const [itemId, setItemId] = useState("");
  const [copies, setCopies] = useState("4");
  const [warehouseId, setWarehouseId] = useState("");
  const [rack, setRack] = useState("");
  const [bins, setBins] = useState<Option[]>([]);
  useEffect(() => {
    if (!warehouseId) return;
    const controller = new AbortController();
    setBins([]);
    setRack("");
    api<{ data: Option[] }>(`/warehouse-bins?warehouseId=${encodeURIComponent(warehouseId)}`, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setBins(data ?? []); }).catch(() => undefined);
    return () => controller.abort();
  }, [warehouseId]);

  useEffect(() => {
    loadAll<Option>("/items").then((list) => {
      setItems(list);
      if (list[0]?.id) setItemId(list[0].id);
    }).catch(() => undefined);
    api<{ data: Option[] }>("/warehouses").then((r) => {
      const list = r.data ?? [];
      setWarehouses(list);
      if (list[0]?.id) setWarehouseId(list[0].id);
    }).catch(() => undefined);
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  const itemHref = `/api/labels/items?ids=${encodeURIComponent(itemId)}&copies=${encodeURIComponent(copies || "1")}`;
  const locationHref = `/api/labels/locations?warehouseId=${encodeURIComponent(warehouseId)}&rack=${encodeURIComponent(rack || "")}`;

  return <>
    <PageHeader title={screen.title} />
    <div style={{ display: "grid", gap: 24, maxWidth: 620 }}>
      <section style={{ borderBottom: "1px solid var(--border)", paddingBottom: 20 }}>
        <h2 style={{ marginTop: 0, fontSize: 15 }}>Label Barcode Barang</h2>
        <div className="form-fields" style={{ marginBottom: 12 }}>
          <label className="form-field"><span>Barang</span>
            <Select value={itemId} onChange={(e) => setItemId(e.target.value)} aria-label="Barang">
              {items.map((i) => <option key={i.id} value={i.id}>{i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name}</option>)}
            </Select>
          </label>
          <label className="form-field"><span>Jumlah cetak</span>
            <input type="number" min={1} max={100} value={copies} onChange={(e) => setCopies(e.target.value)} />
          </label>
        </div>
        <a className="button primary" href={itemHref} target="_blank" rel="noreferrer">
          <Printer size={15} /> Cetak Label Barang
        </a>
      </section>

      <section>
        <h2 style={{ marginTop: 0, fontSize: 15 }}>Label Barcode Rak / Lokasi</h2>
        <div className="form-fields" style={{ marginBottom: 12 }}>
          <label className="form-field"><span>Gudang</span>
            <Select value={warehouseId} onChange={(e) => setWarehouseId(e.target.value)} aria-label="Gudang">
              {warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
            </Select>
          </label>
          <label className="form-field"><span>Kode rak</span>
            <Select value={rack} onChange={(e) => setRack(e.target.value)} aria-label="Kode rak">
              <option value="">{bins.length ? "Pilih rak" : "Belum ada rak"}</option>
              {bins.map((bin) => <option key={bin.id} value={bin.code}>{bin.code}</option>)}
            </Select>
          </label>
        </div>
        {rack ? <a className="button primary" href={locationHref} target="_blank" rel="noreferrer">
          <Printer size={15} /> Cetak label rak
        </a> : <button className="button primary" type="button" disabled><Printer size={15} /> Cetak label rak</button>}
      </section>
    </div>
  </>;
}
