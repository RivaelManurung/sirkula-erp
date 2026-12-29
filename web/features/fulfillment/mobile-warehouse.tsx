"use client";

import { useEffect, useState, useCallback } from "react";
import { ScanBarcode, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatQty } from "@/lib/decimal";
import { makeF5IdempotencyKey, warehouseMobileActionLabels } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

type Option = { id: string; code?: string; name: string; branchId?: string };
type LookupResult = Record<string, unknown>;

export function MobileWarehouseScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [branches, setBranches] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<Option[]>([]);
  const [branchId, setBranchId] = useState("");
  const [warehouseId, setWarehouseId] = useState("");
  const [toWarehouseId, setToWarehouseId] = useState("");
  const [code, setCode] = useState("");
  const [action, setAction] = useState("pick");
  const [qty, setQty] = useState("1");
  const [notes, setNotes] = useState("");
  const [lookup, setLookup] = useState<LookupResult | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => {
      const list = r.data ?? [];
      setBranches(list);
    }).catch(() => undefined);
    api<{ data: Option[] }>("/warehouses").then((r) => {
      const list = r.data ?? [];
      setWarehouses(list);
      if (list[0]?.id) setWarehouseId(list[0].id);
      if (list[0]?.branchId) setBranchId(list[0].branchId);
    }).catch(() => undefined);
  }, []);

  // Stok ada di lookup.stocks per gudang, bukan di akar respons.
  const stock = (lookup?.stocks as { warehouseId: string; availableQty: string }[] | undefined)?.find((row) => row.warehouseId === warehouseId);
  const batch = lookup?.batch as { batchNo: string; qualityStatus: string } | undefined;
  const serial = lookup?.serial as { serialNo: string; qualityStatus: string } | undefined;
  const quality = serial?.qualityStatus ?? batch?.qualityStatus;

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canPost = has(user, "inventory:post");

  async function doLookup(event: React.FormEvent) {
    event.preventDefault();
    if (!code.trim()) return;
    setProblem("");
    setNotice("");
    try {
      const qs = new URLSearchParams({ code: code.trim() });
      if (branchId) qs.set("branchId", branchId);
      const res = await api<{ data: LookupResult }>(`/warehouse/mobile/lookup?${qs}`);
      setLookup(res.data ?? null);
    } catch (e: unknown) {
      setLookup(null);
      setProblem(e instanceof ApiError ? e.message : "Kode tidak ditemukan.");
    }
  }

  async function submitAction() {
    if (!lookup) return;
    setProblem("");
    setNotice("");
    try {
      const res = await api<{ data: { message?: string } }>("/warehouse/mobile/action", {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("wh-mobile") },
        body: JSON.stringify({
          action,
          code: code.trim(),
          branchId,
          warehouseId,
          toWarehouseId: action === "transfer" ? toWarehouseId : "",
          qty,
          notes,
        }),
      });
      setNotice(res.data?.message ?? "Aksi berhasil divalidasi.");
      setCode("");
      setLookup(null);
      setNotes("");
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memproses aksi gudang.");
    }
  }

  return <>
    <PageHeader title={screen.title} />
    <div style={{ maxWidth: 460 }}>
      <div className="form-fields" style={{ marginBottom: 14 }}>
        <label className="form-field"><span>Cabang</span>
          <Select value={branchId} onChange={(e) => { setBranchId(e.target.value); setWarehouseId(warehouses.find((w) => w.branchId === e.target.value)?.id ?? ""); setLookup(null); }} aria-label="Cabang">
            {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
          </Select>
        </label>
        <label className="form-field"><span>Gudang</span>
          <Select value={warehouseId} onChange={(e) => setWarehouseId(e.target.value)} aria-label="Gudang">
            {warehouses.filter((w) => !branchId || w.branchId === branchId).map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
          </Select>
        </label>
      </div>

      <form onSubmit={(e) => void doLookup(e)} style={{ display: "flex", gap: 8, marginBottom: 14 }}>
        <input
          value={code}
          onChange={(e) => setCode(e.target.value)}
          placeholder="Scan barcode / batch / seri"
          aria-label="Scan barcode"
          autoFocus
          style={{ flex: 1, height: 36 }}
        />
        <button type="submit" className="button primary"><ScanBarcode size={15} /> Cari</button>
      </form>

      {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
      <Toast message={notice} onShown={clearNotice} />

      {lookup && (
        <section style={{ borderTop: "1px solid var(--border)", paddingTop: 14 }}>
          <h2 style={{ marginTop: 0, fontSize: 15 }}>{String(lookup.itemName ?? lookup.name ?? lookup.code ?? "Barang")}</h2>
          <p className="muted" style={{ fontSize: 12 }}>
            SKU: {String(lookup.sku ?? "—")} · Stok tersedia di gudang ini: <strong>{formatQty(stock?.availableQty ?? "0")}</strong> {String(lookup.uomCode ?? "")}
            {" "}· Total fisik: {formatQty(String(lookup.totalQty ?? "0"))}
            {batch ? ` · Batch: ${batch.batchNo}` : ""}
            {serial ? ` · Seri: ${serial.serialNo}` : ""}
          </p>
          {quality ? <Status tone={quality === "tersedia" ? "good" : "warn"}>{quality}</Status> : null}

          {canPost && (
            <div style={{ marginTop: 14, display: "grid", gap: 10 }}>
              <label className="form-field"><span>Aksi gudang</span>
                <Select value={action} onChange={(e) => setAction(e.target.value)} aria-label="Aksi gudang">
                  {Object.entries(warehouseMobileActionLabels).map(([v, label]) => <option key={v} value={v}>{label}</option>)}
                </Select>
              </label>
              {action === "transfer" && (
                <label className="form-field"><span>Gudang tujuan</span>
                  <Select value={toWarehouseId} onChange={(e) => setToWarehouseId(e.target.value)} aria-label="Gudang tujuan">
                    <option value="">Pilih gudang tujuan</option>
                    {warehouses.filter((w) => w.id !== warehouseId).map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
                  </Select>
                </label>
              )}
              <label className="form-field"><span>Jumlah</span>
                <input value={qty} onChange={(e) => setQty(e.target.value)} inputMode="decimal" />
              </label>
              <label className="form-field"><span>Catatan</span>
                <input value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="Opsional" />
              </label>
              <button type="button" className="button primary" onClick={() => void submitAction()}>
                Jalankan {warehouseMobileActionLabels[action] ?? action}
              </button>
            </div>
          )}
        </section>
      )}
    </div>
  </>;
}
