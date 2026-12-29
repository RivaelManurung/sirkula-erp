"use client";

import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { Select } from "@/components/select";
import { api, ApiError, has } from "@/lib/api";
import { loadAll } from "./options";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; sku?: string; name: string };

export function ItemVariantsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [items, setItems] = useState<Option[]>([]);
  const [parentId, setParentId] = useState("");
  const [rows, setRows] = useState<Rec[]>();
  const [showCreate, setShowCreate] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    loadAll<Option>("/items").then((list) => {
      setItems(list);
      if (list[0]?.id) setParentId((cur) => cur || list[0].id);
    }).catch(() => undefined);
  }, []);

  useEffect(() => {
    if (!parentId) { setRows([]); return; }
    api<{ data: Rec[] }>(`/items/${encodeURIComponent(parentId)}/variants`)
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat varian barang."); });
  }, [parentId, revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "items:create");

  return <>
    <PageHeader title={screen.title}>
      {canCreate && parentId && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Tambah varian
        </button>
      )}
    </PageHeader>
    <div className="report-filters inline-filters">
      <label className="form-field variant-parent"><span>Barang induk</span>
        <Select value={parentId} onChange={(e) => setParentId(e.target.value)} aria-label="Pilih barang induk">
          <option value="">Pilih barang induk</option>
          {items.map((i) => <option key={i.id} value={i.id}>{i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name}</option>)}
        </Select>
      </label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat varian…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada varian" description="Tambahkan varian ukuran atau warna untuk barang induk yang dipilih." />
        : <DataTable rows={rows} title="Daftar varian barang" columns={[
          { key: "sku", label: "SKU", render: (r) => String(r.sku ?? "—") },
          { key: "name", label: "Nama varian", render: (r) => String(r.name ?? "—") },
          { key: "variantAttributes", label: "Atribut", render: (r) => typeof r.variantAttributes === "object" && r.variantAttributes !== null ? Object.entries(r.variantAttributes).map(([k, v]) => `${k}: ${String(v)}`).join(", ") || "—" : String(r.variantAttributes ?? "—") },
          { key: "active", label: "Status", render: (r) => r.active === false ? "Nonaktif" : "Aktif" },
        ]} />}
    {showCreate && (
      <DocumentForm
        title="Tambah varian barang"
        submitLabel="Simpan varian"
        fields={[
          { name: "sku", label: "SKU varian", required: true, value: "" },
          { name: "name", label: "Nama varian", required: true, value: "" },
          { name: "size", label: "Ukuran (opsional)", value: "" },
          { name: "color", label: "Warna (opsional)", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          const attrs: Record<string, string> = {};
          if (String(v.size ?? "").trim()) attrs.ukuran = String(v.size).trim();
          if (String(v.color ?? "").trim()) attrs.warna = String(v.color).trim();
          await api(`/items/${encodeURIComponent(parentId)}/variants`, {
            method: "POST",
            body: JSON.stringify({ sku: v.sku, name: v.name, variantAttributes: attrs }),
          });
          setShowCreate(false);
          setNotice("Varian barang berhasil ditambahkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}

export function ItemSubstitutesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [items, setItems] = useState<Option[]>([]);
  const [itemId, setItemId] = useState("");
  const [rows, setRows] = useState<Rec[]>();
  const [showCreate, setShowCreate] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    loadAll<Option>("/items").then((list) => {
      setItems(list);
      if (list[0]?.id) setItemId((cur) => cur || list[0].id);
    }).catch(() => undefined);
  }, []);

  useEffect(() => {
    if (!itemId) { setRows([]); return; }
    api<{ data: Rec[] }>(`/items/${encodeURIComponent(itemId)}/substitutes`)
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat barang pengganti."); });
  }, [itemId, revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "items:create");

  async function removeSub(subId: string) {
    try {
      await api(`/items/${encodeURIComponent(itemId)}/substitutes/${encodeURIComponent(subId)}`, { method: "DELETE" });
      setNotice("Relasi barang pengganti dihapus.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menghapus barang pengganti.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && itemId && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Tambah Pengganti
        </button>
      )}
    </PageHeader>
    <div className="report-filters inline-filters">
      <label className="form-field"><span>Barang utama</span>
        <Select value={itemId} onChange={(e) => setItemId(e.target.value)} aria-label="Pilih barang utama">
          <option value="">Pilih barang</option>
          {items.map((i) => <option key={i.id} value={i.id}>{i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name}</option>)}
        </Select>
      </label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat barang pengganti…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada barang pengganti" description="Tentukan alternatif satu atau dua arah untuk barang yang dipilih." />
        : <DataTable rows={rows} title="Daftar barang pengganti" columns={[
          { key: "substituteSku", label: "SKU pengganti", render: (r) => String(r.substituteSku ?? r.sku ?? "—") },
          { key: "substituteItemName", label: "Nama barang pengganti", render: (r) => String(r.substituteItemName ?? "—") },
          { key: "isBidirectional", label: "Arah", render: (r) => r.isBidirectional ? "Dua arah" : "Satu arah" },
          { key: "notes", label: "Catatan", render: (r) => String(r.notes ?? "—") },
          { key: "id", label: "Aksi", render: (r) => canCreate ? (
            <button type="button" className="button" onClick={() => void removeSub(r.id)}><Trash2 size={13} /> Hapus</button>
          ) : "—" },
        ]} />}
    {showCreate && (
      <DocumentForm
        title="Tambah Barang Pengganti"
        submitLabel="Simpan"
        fields={[
          { name: "substituteItemId", label: "Barang pengganti", kind: "select", required: true, value: items.find((i) => i.id !== itemId)?.id ?? "", options: items.filter((i) => i.id !== itemId).map((i) => ({ value: i.id, label: i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name })) },
          { name: "isBidirectional", label: "Dua arah (saling menggantikan)", kind: "check", value: false },
          { name: "notes", label: "Catatan", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api(`/items/${encodeURIComponent(itemId)}/substitutes`, {
            method: "POST",
            body: JSON.stringify({
              substituteItemId: v.substituteItemId,
              isBidirectional: Boolean(v.isBidirectional === true || v.isBidirectional === "true"),
              notes: v.notes,
            }),
          });
          setShowCreate(false);
          setNotice("Barang pengganti ditambahkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}

export function PartnerItemCodesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [parties, setParties] = useState<Option[]>([]);
  const [items, setItems] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    loadAll<Option>("/parties").then(setParties).catch(() => undefined);
    loadAll<Option>("/items").then(setItems).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/partner-item-codes")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat kode barang pihak lain."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["items:create", "contacts:create"]);

  async function removeRow(id: string) {
    try {
      await api(`/partner-item-codes/${encodeURIComponent(id)}`, { method: "DELETE" });
      setNotice("Kode barang pihak lain dihapus.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menghapus kode.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Tambah kode
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat kode barang pihak lain…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada kode barang pihak lain" description="Simpan SKU versi pelanggan atau pemasok agar muncul di dokumen cetak." />
        : <DataTable rows={rows} title="Daftar kode barang pemasok dan pelanggan" columns={[
          { key: "kind", label: "Jenis", render: (r) => r.kind === "supplier" ? "Pemasok" : "Pelanggan" },
          { key: "partyName", label: "Pihak", render: (r) => String(r.partyName ?? "—") },
          { key: "itemName", label: "Barang internal", render: (r) => String(r.itemName ?? r.itemSku ?? "—") },
          { key: "partnerSku", label: "SKU pihak lain", render: (r) => <strong>{String(r.partnerSku ?? "—")}</strong> },
          { key: "partnerName", label: "Nama pihak lain", render: (r) => String(r.partnerName ?? "—") },
          { key: "id", label: "Aksi", render: (r) => canCreate ? (
            <button type="button" className="button" onClick={() => void removeRow(r.id)}><Trash2 size={13} /> Hapus</button>
          ) : "—" },
        ]} />}
    {showCreate && (
      <DocumentForm
        title="Tambah kode barang pihak lain"
        submitLabel="Simpan"
        fields={[
          { name: "kind", label: "Jenis pihak", kind: "select", required: true, value: "customer", options: [{ value: "customer", label: "Pelanggan" }, { value: "supplier", label: "Pemasok" }] },
          { name: "partyId", label: "Kontak", kind: "select", required: true, options: parties.map((p) => ({ value: p.id, label: p.name })) },
          { name: "itemId", label: "Barang internal", kind: "select", required: true, options: items.map((i) => ({ value: i.id, label: i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name })) },
          { name: "partnerSku", label: "SKU versi pihak lain", required: true, value: "" },
          { name: "partnerName", label: "Nama versi pihak lain", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/partner-item-codes", { method: "POST", body: JSON.stringify(v) });
          setShowCreate(false);
          setNotice("Kode barang pihak lain disimpan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
