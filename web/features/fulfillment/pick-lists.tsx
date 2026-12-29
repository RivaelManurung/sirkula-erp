"use client";

import { useEffect, useState, useCallback } from "react";
import { CircleAlert, PackageCheck, Plus, Printer, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { loadAll } from "../catalog/options";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { makeF5IdempotencyKey, pickListStatusLabels } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

// API memakai status "picked" setelah konfirmasi.
const statusLabels = { ...pickListStatusLabels, picked: { label: "Diambil", tone: "warn" as const } };

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name?: string; docNumber?: string; customerName?: string; branchId?: string; status?: string; deliveryStatus?: string; type?: string };

export function PickListsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [orders, setOrders] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [packTarget, setPackTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    loadAll<Option>("/sales-orders?status=posted").then((list) => setOrders(list.filter((order) => !["penuh", "ditutup"].includes(order.deliveryStatus ?? "")))).catch(() => undefined);
    api<{ data: Option[] }>("/warehouses").then((r) => setWarehouses(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/pick-lists")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat daftar ambil."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["inventory:create", "delivery_notes:create"]);
  const canPost = has(user, ["inventory:post", "delivery_notes:post"]);

  async function confirmPick(row: Rec) {
    try {
      await api(`/pick-lists/${encodeURIComponent(row.id)}/confirm`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("pick-confirm") },
        body: JSON.stringify({ version: Number(row.version ?? 1) }),
      });
      setNotice("Daftar ambil berhasil dikonfirmasi.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mengonfirmasi daftar ambil.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Buat daftar ambil
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat daftar ambil…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada daftar ambil" description="Buat daftar ambil (picking) dari pesanan penjualan, lalu kemas (packing) dan cetak label koli." />
        : <DataTable rows={rows} title="Daftar ambil dan kemas" columns={[
          { key: "number", label: "Nomor", render: (r) => String(r.number ?? "Draf") },
          { key: "salesOrderNumber", label: "Pesanan penjualan", render: (r) => String(r.salesOrderNumber ?? "—") },
          { key: "warehouseName", label: "Gudang", render: (r) => String(r.warehouseName ?? "—") },
          { key: "status", label: "Status", render: (r) => {
            const st = statusLabels[String(r.status ?? "draft") as keyof typeof statusLabels] ?? { label: String(r.status ?? "draft") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => (
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              {canPost && r.status === "draft" && (
                <button type="button" className="button" onClick={() => void confirmPick(r)}><PackageCheck size={13} /> Konfirmasi ambil</button>
              )}
              {canPost && r.status === "picked" && (
                <button type="button" className="button primary" onClick={() => setPackTarget(r)}>Kemas (Packing)</button>
              )}
              <a className="button" href={`/api/pick-lists/${encodeURIComponent(r.id)}/label`} target="_blank" rel="noreferrer">
                <Printer size={13} /> Label
              </a>
            </div>
          ) },
        ]} />}

    {showCreate && (
      <DocumentForm
        title="Buat daftar ambil"
        submitLabel="Simpan"
        fields={[
          { name: "salesOrderId", label: "Pesanan penjualan", kind: "select", required: true, options: orders.map((o) => ({ value: o.id, label: [o.docNumber || "Draf", o.customerName].filter(Boolean).join(" — ") })) },
          { name: "warehouseId", label: "Gudang", kind: "select", required: true, options: warehouses.filter((w) => !["quarantine", "transit"].includes(w.type ?? "")).map((w) => ({ value: w.id, label: String(w.name ?? w.code ?? "") })) },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          const branchId = orders.find((o) => o.id === v.salesOrderId)?.branchId;
          const warehouse = warehouses.find((w) => w.id === v.warehouseId);
          if (!branchId || !warehouse) throw new Error("Pilih pesanan penjualan dan gudang.");
          if (warehouse.branchId !== branchId) throw new Error("Gudang harus berada di cabang yang sama dengan pesanan.");
          await api("/pick-lists", { method: "POST", body: JSON.stringify({ ...v, branchId }) });
          setShowCreate(false);
          setNotice("Daftar ambil berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {packTarget && (
      <DocumentForm
        title={`Kemas Koli: ${String(packTarget.number ?? "")}`}
        submitLabel="Simpan Kemasan"
        fields={[
          { name: "packageNo", label: "Nomor koli", required: true, value: "KOLI-1" },
          { name: "weightKg", label: "Berat (kg)", kind: "decimal", value: "1.00" },
          { name: "notes", label: "Catatan kemasan", value: "" },
        ]}
        onClose={() => setPackTarget(null)}
        onSave={async (v) => {
          await api(`/pick-lists/${encodeURIComponent(packTarget.id)}/pack`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("pick-pack") },
            body: JSON.stringify({
              version: Number(packTarget.version ?? 1),
              packages: [{ packageNo: v.packageNo, weightKg: v.weightKg, notes: v.notes }],
            }),
          });
          setPackTarget(null);
          setNotice("Kemasan koli tersimpan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
