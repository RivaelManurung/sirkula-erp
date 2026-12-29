"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Truck } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { loadAll } from "../catalog/options";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { makeF5IdempotencyKey, shipmentStatusLabels } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

const statusLabels = { ...shipmentStatusLabels, in_transit: { label: "Dalam perjalanan", tone: "warn" as const } };
const eventOptions = [
  { value: "in_transit", label: "Dalam perjalanan" },
  { value: "at_hub", label: "Tiba di gudang transit" },
  { value: "out_for_delivery", label: "Sedang diantar" },
  { value: "delivery_failed", label: "Gagal diantar" },
];

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; docNumber?: string; customerName?: string; branchId?: string };

export function ShipmentsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [deliveries, setDeliveries] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [deliverTarget, setDeliverTarget] = useState<Rec | null>(null);
  const [eventTarget, setEventTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    loadAll<Option>("/delivery-notes?status=posted").then(setDeliveries).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/shipments")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat data pengiriman."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "delivery_notes:create");
  const canPost = has(user, "delivery_notes:post");

  async function dispatchShipment(row: Rec) {
    try {
      await api(`/shipments/${encodeURIComponent(row.id)}/dispatch`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("ship-dispatch") },
        body: JSON.stringify({ version: Number(row.version ?? 1) }),
      });
      setNotice("Pengiriman diberangkatkan.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memberangkatkan pengiriman.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Catat Pengiriman
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat pengiriman…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada pengiriman" description="Catat ekspedisi, sopir, kendaraan, nomor resi, dan bukti terima surat jalan." />
        : <DataTable rows={rows} title="Daftar pengiriman dan ekspedisi" columns={[
          { key: "number", label: "Nomor", render: (r) => String(r.number ?? "Draf") },
          { key: "deliveryNoteNumber", label: "Surat jalan", render: (r) => String(r.deliveryNoteNumber ?? "—") },
          { key: "courierName", label: "Ekspedisi", render: (r) => String(r.courierName ?? "—") },
          { key: "driverName", label: "Sopir", render: (r) => String(r.driverName ?? "—") },
          { key: "vehicleNo", label: "Kendaraan", render: (r) => String(r.vehicleNo ?? "—") },
          { key: "trackingNo", label: "No. resi", render: (r) => String(r.trackingNo ?? "—") },
          { key: "receiverName", label: "Penerima", render: (r) => String(r.receiverName ?? "—") },
          { key: "status", label: "Status", render: (r) => {
            const st = statusLabels[String(r.status ?? "draft") as keyof typeof statusLabels] ?? { label: String(r.status ?? "draft") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => (
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              {canPost && r.status === "draft" && (
                <button type="button" className="button" onClick={() => void dispatchShipment(r)}><Truck size={13} /> Kirim</button>
              )}
              {canCreate && (r.status === "dispatched" || r.status === "in_transit") && (
                <button type="button" className="button" onClick={() => setEventTarget(r)}>+ Lacak</button>
              )}
              {canPost && (r.status === "dispatched" || r.status === "in_transit") && (
                <button type="button" className="button primary" onClick={() => setDeliverTarget(r)}>Bukti terima</button>
              )}
            </div>
          ) },
        ]} />}

    {showCreate && (
      <DocumentForm
        title="Catat Pengiriman & Ekspedisi"
        submitLabel="Simpan"
        fields={[
          { name: "deliveryNoteId", label: "Surat jalan", kind: "select", required: true, options: deliveries.map((d) => ({ value: d.id, label: [d.docNumber || "Draf", d.customerName].filter(Boolean).join(" — ") })) },
          { name: "courierName", label: "Nama ekspedisi", required: true, value: "Armada Sendiri" },
          { name: "driverName", label: "Nama sopir", value: "" },
          { name: "vehicleNo", label: "Nomor polisi kendaraan", value: "" },
          { name: "trackingNo", label: "Nomor resi", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          const branchId = deliveries.find((d) => d.id === v.deliveryNoteId)?.branchId;
          if (!branchId) throw new Error("Pilih surat jalan.");
          await api("/shipments", { method: "POST", body: JSON.stringify({ ...v, branchId }) });
          setShowCreate(false);
          setNotice("Data pengiriman berhasil dicatat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {eventTarget && (
      <DocumentForm
        title={`Tambah Riwayat Pelacakan: ${String(eventTarget.number ?? "")}`}
        submitLabel="Simpan"
        fields={[
          { name: "status", label: "Status", kind: "select", required: true, value: "in_transit", options: eventOptions },
          { name: "location", label: "Lokasi", required: true, value: "" },
          { name: "notes", label: "Keterangan", required: true, value: "Dalam perjalanan menuju tujuan" },
        ]}
        onClose={() => setEventTarget(null)}
        onSave={async (v) => {
          await api(`/shipments/${encodeURIComponent(eventTarget.id)}/events`, {
            method: "POST",
            body: JSON.stringify(v),
          });
          setEventTarget(null);
          setNotice("Riwayat pelacakan ditambahkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {deliverTarget && (
      <DocumentForm
        title={`Konfirmasi Bukti Terima: ${String(deliverTarget.number ?? "")}`}
        submitLabel="Tandai Diterima"
        fields={[
          { name: "receiverName", label: "Nama penerima", required: true, value: "" },
          { name: "deliveredAt", label: "Tanggal diterima", kind: "date", required: true, value: today() },
          { name: "podNotes", label: "Catatan bukti terima", kind: "textarea", value: "" },
        ]}
        onClose={() => setDeliverTarget(null)}
        onSave={async (v) => {
          await api(`/shipments/${encodeURIComponent(deliverTarget.id)}/deliver`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("ship-deliver") },
            body: JSON.stringify({
              version: Number(deliverTarget.version ?? 1),
              receiverName: v.receiverName,
              deliveredAt: `${v.deliveredAt}T12:00:00Z`,
              podNotes: v.podNotes,
            }),
          });
          setDeliverTarget(null);
          setNotice("Bukti terima tersimpan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
