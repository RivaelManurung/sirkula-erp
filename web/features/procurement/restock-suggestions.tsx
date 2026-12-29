"use client";

import { useEffect, useState, useCallback } from "react";
import { CircleAlert, PackagePlus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { isPositiveDecimalString } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name: string; active?: boolean; type?: string; branchId?: string };

export function RestockSuggestionsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<Option[]>([]);
  const [branchId, setBranchId] = useState("");
  const [warehouseId, setWarehouseId] = useState("");
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [showPrModal, setShowPrModal] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    api<{ data: Option[] }>("/warehouses").then((r) => setWarehouses((r.data ?? []).filter((warehouse) => warehouse.active !== false && !["transit", "quarantine"].includes(warehouse.type ?? "")))).catch(() => undefined);
  }, []);

  useEffect(() => {
    const qs = new URLSearchParams();
    if (branchId) qs.set("branchId", branchId);
    if (warehouseId) qs.set("warehouseId", warehouseId);
    api<{ data: Rec[] }>(`/inventory/restock-suggestions${qs.size ? `?${qs}` : ""}`)
      .then((r) => {
        const list = (r.data ?? []).map((x, idx) => ({
          ...x,
          id: `${String(x.itemId ?? idx)}::${String(x.warehouseId ?? "all")}`,
        }));
        setRows(list);
        setSelectedIds([]);
        setProblem("");
      })
      .catch((e: unknown) => {
        setRows([]);
        setProblem(e instanceof ApiError ? e.message : "Gagal memuat saran restock.");
      });
  }, [branchId, warehouseId, revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreatePr = has(user, "purchase_orders:create");

  return <>
    <PageHeader title={screen.title}>
      {canCreatePr && rows && rows.length > 0 && (
        <button
          type="button"
          className="button primary"
          disabled={selectedIds.length === 0}
          onClick={() => setShowPrModal(true)}
        >
          <PackagePlus size={15} /> Buat Permintaan Pembelian ({selectedIds.length})
        </button>
      )}
    </PageHeader>

    <div className="report-filters inline-filters">
      <label className="form-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => { setBranchId(e.target.value); setWarehouseId(""); }} aria-label="Filter cabang">
          <option value="">Semua cabang</option>
          {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select>
      </label>
      <label className="form-field"><span>Gudang</span>
        <Select value={warehouseId} onChange={(e) => setWarehouseId(e.target.value)} aria-label="Filter gudang">
          <option value="">Semua gudang</option>
          {warehouses.filter((w) => !branchId || branchId === w.branchId).map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
        </Select>
      </label>
    </div>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat saran restock…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada saran restock" description="Semua barang memiliki proyeksi stok di atas batas minimum atau batas minimum belum diatur." />
        : <DataTable
            rows={rows}
            title="Daftar saran restock"
            selectable={canCreatePr}
            selectedIds={selectedIds}
            onSelectionChange={setSelectedIds}
            columns={[
              { key: "sku", label: "SKU", render: (r) => String(r.sku ?? r.itemCode ?? "—") },
              { key: "itemName", label: "Nama barang", render: (r) => String(r.itemName ?? r.name ?? "—") },
              { key: "scope", label: "Cakupan", render: (r) => r.scope === "global" ? "Semua gudang reguler" : String(r.warehouseName || "—") },
              { key: "onHandQty", label: "Stok fisik", numeric: true, render: (r) => formatQty(String(r.onHandQty ?? "0")) },
              { key: "reservedQty", label: "Reservasi", numeric: true, render: (r) => formatQty(String(r.reservedQty ?? "0")) },
              { key: "incomingQty", label: "Dipesan", numeric: true, render: (r) => formatQty(String(r.incomingQty ?? "0")) },
              { key: "projectedQty", label: "Proyeksi", numeric: true, render: (r) => {
                const proj = String(r.projectedQty ?? "0");
                return <Status tone={isPositiveDecimalString(String(r.suggestedQty ?? "0")) ? "warn" : "good"}>{formatDecimal(proj)}</Status>;
              } },
              { key: "minStockQty", label: "Min", numeric: true, render: (r) => formatQty(String(r.minStockQty ?? "0")) },
              { key: "maxStockQty", label: "Max", numeric: true, render: (r) => isPositiveDecimalString(String(r.maxStockQty ?? "0")) ? formatQty(String(r.maxStockQty)) : "—" },
              { key: "reorderQty", label: "Jumlah pesan ulang", numeric: true, render: (r) => isPositiveDecimalString(String(r.reorderQty ?? "0")) ? formatQty(String(r.reorderQty)) : "—" },
              { key: "leadTimeDays", label: "Waktu tunggu (hari)", numeric: true, render: (r) => String(r.leadTimeDays ?? 0) },
              { key: "suggestedQty", label: "Saran beli", numeric: true, render: (r) => <strong>{formatQty(String(r.suggestedQty ?? "0"))}</strong> },
            ]}
          />}

    {showPrModal && rows && (
      <DocumentForm
        title="Buat Draf Permintaan Pembelian"
        submitLabel="Buat Draf"
        fields={[
          {
            name: "branchId",
            label: "Cabang",
            kind: "select",
            required: true,
            value: branchId || branches[0]?.id || "",
            options: branches.map((b) => ({ value: b.id, label: b.name })),
          },
          { name: "notes", label: "Catatan", kind: "textarea", value: "Dibuat dari saran restock" },
        ]}
        onClose={() => setShowPrModal(false)}
        onSave={async (values) => {
          const picked = rows.filter((r) => selectedIds.includes(r.id));
          const lines = picked
            .filter((r) => isPositiveDecimalString(String(r.suggestedQty ?? "0")))
            .map((r) => ({
              itemId: String(r.itemId ?? ""),
              warehouseId: String(r.warehouseId ?? warehouseId ?? ""),
              uomId: String(r.uomId ?? r.baseUomId ?? ""),
              qty: String(r.suggestedQty ?? "0"),
            }));
          if (!lines.length) throw new ApiError(400, "Tidak ada barang terpilih dengan saran beli > 0.");
          await api("/inventory/restock-suggestions/generate-pr", {
            method: "POST",
            body: JSON.stringify({
              branchId: values.branchId,
              notes: values.notes,
              lines,
            }),
          });
          setShowPrModal(false);
          setNotice("Draf permintaan pembelian berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
