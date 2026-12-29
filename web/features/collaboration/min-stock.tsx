"use client";

import { Select } from "@/components/select";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { compareDecimalStrings, computeShortageQty } from "@/lib/finance-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function MinStockScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [onlyBelow, setOnlyBelow] = useState(true);
  const [branchId, setBranchId] = useState("");
  const [branches, setBranches] = useState<{ id: string; name: string }[]>([]);
  const [editTarget, setEditTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    const qs = new URLSearchParams();
    if (onlyBelow) qs.set("onlyBelow", "true");
    if (branchId) qs.set("branchId", branchId);
    api<{ data: Rec[] }>(`/inventory/min-stock${qs.size ? `?${qs}` : ""}`)
      .then((r) => { setRows((r.data ?? []).map((x, i) => ({ ...x, id: String(x.itemId ?? x.id ?? i) }))); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat stok minimum."); });
  }, [onlyBelow, branchId, revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, ["items:create", "inventory:create"]);

  return <>
    <PageHeader title={screen.title} />
    <div className="report-filters inline-filters">
      <label className="form-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
          <option value="">Semua cabang</option>
          {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
      <label className="form-field" style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
        <input type="checkbox" checked={onlyBelow} onChange={(e) => setOnlyBelow(e.target.checked)} />
        <span>Hanya di bawah batas minimum</span>
      </label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat stok minimum…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Tidak ada barang di bawah batas minimum" description="Semua stok tersedia berada di atas batas minimum atau batas belum diatur." />
        : <DataTable rows={rows} title="Daftar stok minimum" columns={[
          { key: "sku", label: "SKU", render: (r) => String(r.sku ?? r.itemCode ?? "—") },
          { key: "itemName", label: "Nama barang", render: (r) => String(r.itemName ?? r.name ?? "—") },
          { key: "warehouseName", label: "Gudang", render: (r) => String(r.warehouseName ?? "Semua gudang") },
          { key: "availableQty", label: "Tersedia", numeric: true, render: (r) => formatQty(String(r.availableQty ?? "0")) },
          { key: "minStockQty", label: "Batas min.", numeric: true, render: (r) => formatQty(String(r.minStockQty ?? "0")) },
          { key: "shortageQty", label: "Kurang", numeric: true, render: (r) => {
            const val = String(r.shortageQty ?? computeShortageQty(String(r.minStockQty ?? "0"), String(r.availableQty ?? "0")));
            return compareDecimalStrings(val, "0") > 0
              ? <Status tone="bad">{formatDecimal(val)}</Status>
              : <span className="muted">0</span>;
          } },
          { key: "id", label: "Aksi", render: (r) => canEdit ? (
            <button type="button" className="button" onClick={() => setEditTarget(r)}>Atur batas</button>
          ) : "—" },
        ]} />}

    {editTarget && (
      <DocumentForm
        title={`Atur stok minimum: ${String(editTarget.itemName ?? editTarget.sku ?? "")}`}
        submitLabel="Simpan"
        fields={[
          { name: "minStockQty", label: "Stok minimum", kind: "decimal", required: true, value: String(editTarget.minStockQty ?? "0.00") },
          { name: "reorderQty", label: "Jumlah pesan ulang", kind: "decimal", value: String(editTarget.reorderQty ?? "0.00") },
        ]}
        onClose={() => setEditTarget(null)}
        onSave={async (v) => {
          await api(`/items/${encodeURIComponent(String(editTarget.itemId ?? editTarget.id))}/min-stock`, {
            method: "PUT",
            body: JSON.stringify(v),
          });
          setEditTarget(null);
          setNotice("Batas stok minimum diperbarui.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
