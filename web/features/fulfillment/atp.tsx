"use client";

import { useEffect, useState } from "react";
import { CalendarCheck, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { api, ApiError } from "@/lib/api";
import { loadAll } from "../catalog/options";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";

type Option = { id: string; code?: string; sku?: string; name: string };
type AtpResult = Record<string, unknown>;

export function AtpScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const [items, setItems] = useState<Option[]>([]);
  const [branches, setBranches] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<Option[]>([]);
  const [itemId, setItemId] = useState("");
  const [branchId, setBranchId] = useState("");
  const [warehouseId, setWarehouseId] = useState("");
  const [requiredQty, setRequiredQty] = useState("1");
  const [result, setResult] = useState<AtpResult | null>(null);
  const [problem, setProblem] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    loadAll<Option>("/items").then((list) => {
      setItems(list);
      if (list[0]?.id) setItemId(list[0].id);
    }).catch(() => undefined);
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    api<{ data: Option[] }>("/warehouses").then((r) => setWarehouses(r.data ?? [])).catch(() => undefined);
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  async function checkAtp(event: React.FormEvent) {
    event.preventDefault();
    if (!itemId) { setProblem("Pilih barang terlebih dahulu."); return; }
    setLoading(true);
    setProblem("");
    try {
      const qs = new URLSearchParams({ itemId, requiredQty: requiredQty || "1" });
      if (branchId) qs.set("branchId", branchId);
      if (warehouseId) qs.set("warehouseId", warehouseId);
      const res = await api<{ data: AtpResult }>(`/inventory/atp?${qs}`);
      setResult(res.data ?? null);
    } catch (e: unknown) {
      setResult(null);
      setProblem(e instanceof ApiError ? e.message : "Gagal memeriksa ketersediaan kirim.");
    } finally {
      setLoading(false);
    }
  }

  return <>
    <PageHeader title={screen.title} />
    <form onSubmit={(e) => void checkAtp(e)} style={{ maxWidth: 680, marginBottom: 20 }}>
      <div className="form-fields">
        <label className="form-field"><span>Barang *</span>
          <Select value={itemId} onChange={(e) => setItemId(e.target.value)} aria-label="Barang">
            <option value="">Pilih barang</option>
            {items.map((i) => <option key={i.id} value={i.id}>{i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name}</option>)}
          </Select>
        </label>
        <label className="form-field"><span>Cabang</span>
          <Select value={branchId} onChange={(e) => setBranchId(e.target.value)} aria-label="Cabang">
            <option value="">Semua cabang</option>
            {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
          </Select>
        </label>
        <label className="form-field"><span>Gudang</span>
          <Select value={warehouseId} onChange={(e) => setWarehouseId(e.target.value)} aria-label="Gudang">
            <option value="">Semua gudang</option>
            {warehouses.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
          </Select>
        </label>
        <label className="form-field"><span>Jumlah dibutuhkan</span>
          <input value={requiredQty} onChange={(e) => setRequiredQty(e.target.value)} inputMode="decimal" />
        </label>
      </div>
      <div style={{ marginTop: 12 }}>
        <button type="submit" className="button primary" disabled={loading}>
          <CalendarCheck size={15} /> {loading ? "Memeriksa…" : "Cek Tanggal Janji Kirim"}
        </button>
      </div>
    </form>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}

    {result && (
      <section style={{ borderTop: "1px solid var(--border)", paddingTop: 16, maxWidth: 680 }}>
        <h2 style={{ marginTop: 0, fontSize: 15 }}>Ketersediaan kirim</h2>
        <dl className="detail-grid" style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: "10px 24px" }}>
          <div><dt className="muted">Stok fisik</dt><dd style={{ margin: 0, fontVariantNumeric: "tabular-nums" }}>{formatDecimal(String(result.onHandQty ?? "0"))}</dd></div>
          <div><dt className="muted">Reservasi aktif</dt><dd style={{ margin: 0, fontVariantNumeric: "tabular-nums" }}>{formatDecimal(String(result.reservedQty ?? "0"))}</dd></div>
          <div><dt className="muted">Stok tersedia</dt><dd style={{ margin: 0, fontVariantNumeric: "tabular-nums" }}><strong>{formatDecimal(String(result.availableQty ?? "0"))}</strong></dd></div>
          <div><dt className="muted">Rencana terima PO</dt><dd style={{ margin: 0, fontVariantNumeric: "tabular-nums" }}>{formatDecimal(String(result.incomingQty ?? "0"))}</dd></div>
          <div>
            <dt className="muted">Tanggal janji kirim</dt>
            <dd style={{ margin: 0 }}>
              <Status tone={result.promisedShipDate ? "good" : "warn"}>
                {String(result.promisedShipDate ?? "Belum tersedia")}
              </Status>
            </dd>
          </div>
          <div><dt className="muted">Status pemenuhan</dt><dd style={{ margin: 0 }}>{result.canFulfillNow ? "Bisa kirim sekarang" : "Menunggu penerimaan"}</dd></div>
        </dl>
      </section>
    )}
  </>;
}
