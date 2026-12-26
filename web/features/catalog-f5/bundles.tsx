"use client";

import { useEffect, useState } from "react";
import { CircleAlert, Layers, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; sku?: string; name: string };

export function BundlesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [items, setItems] = useState<Option[]>([]);
  const [expanded, setExpanded] = useState<{ bundle: Rec; components: Rec[] } | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/items").then((r) => setItems(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/bundles")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat paket jual."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "items:create");

  async function viewExpand(bundle: Rec) {
    try {
      const res = await api<{ data: Rec[] | { components?: Rec[] } }>(`/bundles/${encodeURIComponent(bundle.id)}/expand?qty=1`);
      const comps = Array.isArray(res.data) ? res.data : (res.data?.components ?? []);
      setExpanded({ bundle, components: comps.map((c, idx) => ({ ...c, id: String(c.id ?? c.itemId ?? idx) })) });
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mengurai komponen paket.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Buat Paket
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat paket jual…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada paket jual" description="Paket jual (bundle) adalah barang induk tanpa stok yang mengeluarkan komponennya saat terjual." />
        : <DataTable rows={rows} title="Daftar paket jual" columns={[
          { key: "code", label: "Kode", render: (r) => String(r.code ?? r.sku ?? "—") },
          { key: "name", label: "Nama paket", render: (r) => String(r.name ?? r.itemName ?? "—") },
          { key: "componentCount", label: "Jml komponen", numeric: true, render: (r) => String(r.componentCount ?? (Array.isArray(r.items) ? r.items.length : 0)) },
          { key: "active", label: "Status", render: (r) => r.active === false ? "Nonaktif" : "Aktif" },
          { key: "id", label: "Aksi", render: (r) => (
            <button type="button" className="button" onClick={() => void viewExpand(r)}><Layers size={13} /> Lihat komponen</button>
          ) },
        ]} />}

    {expanded && (
      <section style={{ marginTop: 20, borderTop: "1px solid var(--border)", paddingTop: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
          <h2 style={{ margin: 0, fontSize: 15 }}>Komponen paket (qty 1): {String(expanded.bundle.name ?? expanded.bundle.code ?? "")}</h2>
          <button type="button" className="button" onClick={() => setExpanded(null)}>Tutup</button>
        </div>
        <DataTable rows={expanded.components} title="Komponen paket" columns={[
          { key: "sku", label: "SKU", render: (r) => String(r.sku ?? r.itemCode ?? "—") },
          { key: "itemName", label: "Nama komponen", render: (r) => String(r.itemName ?? r.name ?? "—") },
          { key: "qty", label: "Qty", numeric: true, render: (r) => formatDecimal(String(r.qty ?? "0")) },
          { key: "uomCode", label: "Satuan", render: (r) => String(r.uomCode ?? "—") },
        ]} />
      </section>
    )}

    {showCreate && (
      <DocumentForm
        title="Buat Paket Jual"
        submitLabel="Simpan Paket"
        fields={[
          { name: "parentItemId", label: "Barang induk paket", kind: "select", required: true, value: items[0]?.id ?? "", options: items.map((i) => ({ value: i.id, label: i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name })) },
          { name: "name", label: "Nama paket", required: true, value: "" },
          { name: "componentItemId", label: "Komponen awal", kind: "select", required: true, value: items[1]?.id ?? items[0]?.id ?? "", options: items.map((i) => ({ value: i.id, label: i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name })) },
          { name: "componentQty", label: "Qty komponen", kind: "decimal", required: true, value: "1.00" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/bundles", {
            method: "POST",
            body: JSON.stringify({
              parentItemId: v.parentItemId,
              name: v.name,
              items: [{ itemId: v.componentItemId, qty: v.componentQty }],
            }),
          });
          setShowCreate(false);
          setNotice("Paket jual berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
