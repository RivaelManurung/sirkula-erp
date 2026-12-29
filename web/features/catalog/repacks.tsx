"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { itemOptions, loadAll, type ItemOption } from "./options";
import { repackBody } from "./payload";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { makeF5IdempotencyKey, repackStatusLabels } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; sku?: string; name: string };

export function RepacksScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [warehouses, setWarehouses] = useState<(Option & { branchId: string })[]>([]);
  const [items, setItems] = useState<ItemOption[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [cancelTarget, setCancelTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    api<{ data: (Option & { branchId: string })[] }>("/warehouses").then((r) => setWarehouses(r.data ?? [])).catch(() => undefined);
    loadAll<ItemOption>("/items").then(setItems).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/repacks")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat repack."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "inventory:create");
  const canPost = has(user, "inventory:post");
  const canCancel = has(user, "inventory:cancel");

  async function postDoc(row: Rec) {
    try {
      await api(`/repacks/${encodeURIComponent(row.id)}/post`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("repack-post") },
        body: JSON.stringify({ version: Number(row.version ?? 1) }),
      });
      setNotice("Dokumen rakit/pecah berhasil diposting.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memposting repack.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Buat Repack
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat dokumen repack…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada rakit/pecah" description="Ubah bahan menjadi paket atau pecah paket tanpa work order." />
        : <DataTable rows={rows} title="Daftar rakit/pecah" columns={[
          { key: "number", label: "Nomor", render: (r) => String(r.number ?? "Draf") },
          { key: "postingDate", label: "Tanggal", render: (r) => String(r.postingDate ?? "—") },
          { key: "branchId", label: "Cabang", render: (r) => branches.find((b) => b.id === r.branchId)?.name ?? "—" },
          { key: "notes", label: "Catatan", render: (r) => String(r.notes ?? "—") },
          { key: "status", label: "Status", render: (r) => {
            const st = repackStatusLabels[String(r.status ?? "draft")] ?? { label: String(r.status ?? "draft") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => (
            <div style={{ display: "flex", gap: 6 }}>
              {canPost && r.status === "draft" && (
                <button type="button" className="button primary" onClick={() => void postDoc(r)}>Posting</button>
              )}
              {canCancel && r.status === "posted" && (
                <button type="button" className="button" onClick={() => setCancelTarget(r)}>Batalkan</button>
              )}
            </div>
          ) },
        ]} />}

    {showCreate && (
      <DocumentForm
        title="Buat Rakit/Pecah (Repack)"
        submitLabel="Simpan Draf"
        fields={[
          { name: "warehouseId", label: "Gudang (menentukan cabang)", kind: "select", required: true, options: warehouses.map((w) => ({ value: w.id, label: [w.name, branches.find((b) => b.id === w.branchId)?.name].filter(Boolean).join(" — ") })) },
          { name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: today() },
          { name: "inItemId", label: "Barang bahan (keluar)", kind: "select", required: true, options: itemOptions(items) },
          { name: "inQty", label: "Jumlah bahan", kind: "decimal", required: true, value: "1.00" },
          { name: "outItemId", label: "Barang hasil (masuk)", kind: "select", required: true, options: itemOptions(items) },
          { name: "outQty", label: "Jumlah hasil", kind: "decimal", required: true, value: "1.00" },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/repacks", {
            method: "POST",
            body: JSON.stringify(repackBody(v, items, warehouses)),
          });
          setShowCreate(false);
          setNotice("Draf repack berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {cancelTarget && (
      <DocumentForm
        title={`Batalkan Repack: ${String(cancelTarget.number ?? "")}`}
        submitLabel="Batalkan"
        fields={[{ name: "reason", label: "Alasan pembatalan", kind: "textarea", required: true, value: "" }]}
        onClose={() => setCancelTarget(null)}
        onSave={async (v) => {
          await api(`/repacks/${encodeURIComponent(cancelTarget.id)}/cancel`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("repack-cancel") },
            body: JSON.stringify({ version: Number(cancelTarget.version ?? 1), reason: v.reason }),
          });
          setCancelTarget(null);
          setNotice("Repack dibatalkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
