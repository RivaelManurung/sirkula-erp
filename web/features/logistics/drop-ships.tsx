"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Trash2, Truck } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm, type Field } from "@/components/document-form";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal, parseIdrQty } from "@/lib/decimal";
import { dropShipStatusLabels } from "@/lib/asset-budget-labels";
import { Toast } from "@/components/toast";

type DropShip = {
  id: string; number: string; branchName: string; vendorName: string; customerName: string;
  docDate: string; status: string; trackingNumber: string; version: number;
};
type Named = { id: string; name: string };
type Order = { id: string; number?: string; docNumber?: string; vendorName?: string; customerName?: string };
type Line = { key: number; itemId: string; qty: string };

export function DropShipsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<DropShip[]>();
  const [branches, setBranches] = useState<Named[]>([]);
  const [vendors, setVendors] = useState<Named[]>([]);
  const [customers, setCustomers] = useState<Named[]>([]);
  const [items, setItems] = useState<Named[]>([]);
  const [salesOrders, setSalesOrders] = useState<Order[]>([]);
  const [purchaseOrders, setPurchaseOrders] = useState<Order[]>([]);
  const [lines, setLines] = useState<Line[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [action, setAction] = useState<{ row: DropShip; kind: "dispatch" | "deliver" | "cancel" } | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const load = <T,>(url: string, set: (rows: T[]) => void) => api<{ data: T[] }>(url).then((r) => set(r.data ?? [])).catch(() => undefined);
    load("/branches", setBranches);
    load("/parties?kind=supplier&limit=200", setVendors);
    load("/parties?kind=customer&limit=200", setCustomers);
    load("/items?limit=200", setItems);
    load("/sales-orders?limit=200", setSalesOrders);
    load("/purchase-orders?limit=200", setPurchaseOrders);
  }, []);

  useEffect(() => {
    api<{ data: DropShip[] }>("/drop-ships")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: Error) => { setRows([]); setProblem(e.message); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["sales_orders:create", "purchase_orders:create"]);
  const canProcess = has(user, ["sales_orders:create", "purchase_orders:create", "sales_orders:post", "purchase_orders:post"]);
  const canCancel = has(user, ["sales_orders:cancel", "purchase_orders:cancel"]);
  const options = (list: Named[]) => list.map((x) => ({ value: x.id, label: x.name }));
  const orderOptions = (list: Order[]) => list.map((o) => ({ value: o.id, label: `${o.number ?? o.docNumber ?? "Draf"} · ${o.vendorName ?? o.customerName ?? ""}` }));

  const patch = (key: number, part: Partial<Line>) => setLines((all) => all.map((l) => l.key === key ? { ...l, ...part } : l));
  const lineEditor: Field = {
    name: "lines", label: "Barang", render: () => <div role="group" aria-label="Barang">
      <div className="drop-ship-row muted"><span>Barang</span><span>Jumlah dasar</span></div>
      {lines.map((line, index) => <div key={line.key} className="drop-ship-row">
        <Select aria-label={`Barang baris ${index + 1}`} value={line.itemId} onChange={(e) => patch(line.key, { itemId: e.target.value })}>
          <option value="">Pilih barang</option>
          {items.map((i) => <option key={i.id} value={i.id}>{i.name}</option>)}
        </Select>
        <input aria-label={`Jumlah dalam satuan dasar, baris ${index + 1}`} placeholder="Jumlah dasar" inputMode="decimal" value={line.qty} onChange={(e) => patch(line.key, { qty: e.target.value })} />
        <button type="button" className="button icon-button" aria-label="Hapus baris" disabled={lines.length === 1} onClick={() => setLines((all) => all.filter((l) => l.key !== line.key))}><Trash2 size={14} /></button>
      </div>)}
      <button type="button" className="button" onClick={() => setLines((all) => [...all, { key: Date.now(), itemId: "", qty: "" }])}><Plus size={14} /> Tambah baris</button>
    </div>,
  };

  const done = (message: string) => { setShowCreate(false); setAction(null); setNotice(message); setRevision((x) => x + 1); };

  return <>
    {!showCreate && <>
    <PageHeader title={screen.title}>
      {canCreate && <button type="button" className="button primary" onClick={() => { setLines([{ key: 1, itemId: "", qty: "" }]); setShowCreate(true); }}>
        <Plus size={15} /> Buat drop-ship
      </button>}
    </PageHeader>
    <p className="notice" role="status">Pemasok mengirim langsung ke pelanggan tanpa mutasi stok gudang.</p>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat drop-ship…" />
      : rows.length === 0 ? <EmptyState icon={Truck} title="Belum ada drop-ship" description="Catat pengiriman langsung pemasok ke pelanggan." />
      : <DataTable rows={rows} title="Daftar drop-ship" columns={[
        { key: "number", label: "Nomor", render: (r) => r.number },
        { key: "docDate", label: "Tanggal", render: (r) => r.docDate },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "vendorName", label: "Pemasok", render: (r) => r.vendorName },
        { key: "customerName", label: "Pelanggan", render: (r) => r.customerName },
        { key: "trackingNumber", label: "Resi", render: (r) => r.trackingNumber || "—" },
        { key: "status", label: "Status", render: (r) => <Status tone={dropShipStatusLabels[r.status]?.tone}>{dropShipStatusLabels[r.status]?.label ?? r.status}</Status> },
        { key: "actions", label: "Aksi", render: (r) => ((canProcess || canCancel) && (r.status === "draft" || r.status === "dispatched")) ? <div className="inline-actions">
          {canProcess && r.status === "draft" && <button type="button" className="button" onClick={() => setAction({ row: r, kind: "dispatch" })}>Kirim</button>}
          {canProcess && r.status === "dispatched" && <button type="button" className="button primary" onClick={() => setAction({ row: r, kind: "deliver" })}>Diterima</button>}
          {canCancel && (r.status === "draft" || r.status === "dispatched") && <button type="button" className="button" onClick={() => setAction({ row: r, kind: "cancel" })}>Batalkan</button>}
        </div> : null },
      ]} />}

    </>}
    {showCreate && <DocumentForm page pageList={{ label: screen.title, href: path }}
      title="Buat pengiriman langsung"
      submitLabel="Simpan draf"
      fields={[
        { name: "branchId", label: "Cabang", kind: "select", required: true, value: user.branches[0]?.id ?? "", options: options(branches) },
        { name: "docDate", label: "Tanggal", kind: "date", value: today(), required: true },
        { name: "vendorId", label: "Pemasok", kind: "select", required: true, options: options(vendors) },
        { name: "customerId", label: "Pelanggan", kind: "select", required: true, options: options(customers) },
        { name: "salesOrderId", label: "Pesanan penjualan (opsional)", kind: "select", options: orderOptions(salesOrders) },
        { name: "purchaseOrderId", label: "Pesanan pembelian (opsional)", kind: "select", options: orderOptions(purchaseOrders) },
        { name: "notes", label: "Catatan", kind: "textarea" },
        lineEditor,
      ]}
      onClose={() => setShowCreate(false)}
      onSave={async ({ lines: _ignored, ...values }) => {
        const payload = lines.map((l) => {
          const qty = parseIdrQty(l.qty, 6);
          if (!l.itemId || qty === null) throw new Error("Setiap baris wajib berisi barang dan kuantitas yang valid.");
          return { itemId: l.itemId, qty };
        });
        await api("/drop-ships", { method: "POST", body: JSON.stringify({ ...values, lines: payload }) });
        done("Draf drop-ship dibuat.");
      }}
    />}

    {action && <DocumentForm
      title={{ dispatch: "Tandai dikirim pemasok", deliver: "Tandai diterima pelanggan", cancel: "Batalkan drop-ship" }[action.kind]}
      description={`${action.row.number} · ${action.row.customerName}`}
      submitLabel={action.kind === "cancel" ? "Batalkan drop-ship" : "Simpan"}
      fields={action.kind === "dispatch" ? [{ name: "trackingNumber", label: "Nomor resi (opsional)", value: action.row.trackingNumber }]
        : action.kind === "deliver" ? [
          { name: "receiverName", label: "Nama penerima", required: true },
          { name: "deliveredAt", label: "Tanggal terima", kind: "date", required: true },
        ] : [{ name: "reason", label: "Alasan pembatalan", kind: "textarea", required: true }]}
      onClose={() => setAction(null)}
      onSave={async (values) => {
        await api(`/drop-ships/${encodeURIComponent(action.row.id)}/${action.kind}`, { method: "POST", body: JSON.stringify({ ...values, version: action.row.version }) });
        done("Status drop-ship diperbarui.");
      }}
    />}
  </>;
}
