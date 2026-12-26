"use client";

import { useEffect, useState } from "react";
import { ArrowDown, ArrowUp, Download, Plus, ShieldAlert, SlidersHorizontal, X } from "lucide-react";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { useSession } from "@/components/session";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { CustomControl, type CustomDef, type CustomEntity } from "@/components/custom-fields";

const entities: Record<CustomEntity, { label: string; permission: string }> = {
  item: { label: "Barang", permission: "items" },
  party: { label: "Kontak", permission: "contacts" },
  sales_order: { label: "Pesanan penjualan", permission: "sales_orders" },
  purchase_order: { label: "Pesanan pembelian", permission: "purchase_orders" },
};
const types: Record<string, string> = {
  text: "Teks", textarea: "Teks panjang", number: "Angka", date: "Tanggal", boolean: "Ya/Tidak",
  select: "Pilihan", multiselect: "Pilihan ganda", link: "Tautan",
};
const keyOf = (label: string) => label.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^[^a-z]+|_+$/g, "").slice(0, 49);

export function CustomFieldsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [entity, setEntity] = useState<CustomEntity>("item");
  const [rows, setRows] = useState<CustomDef[]>();
  const [editing, setEditing] = useState<CustomDef | "new">();
  const [problem, setProblem] = useState("");
  const [revision, setRevision] = useState(0);
  const canEdit = has(user, "admin_settings:create");

  useEffect(() => {
    setRows(undefined);
    api<{ data: CustomDef[] }>(`/custom-fields?entity=${entity}&includeInactive=true`)
      .then((result) => { setRows(result.data ?? []); setProblem(""); })
      .catch((failure: unknown) => { setRows([]); setProblem((failure as Error).message); });
  }, [entity, revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const reload = () => setRevision((current) => current + 1);
  const update = (id: string, body: unknown) => api(`/custom-fields/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(body) });

  async function run(action: () => Promise<unknown>) {
    setProblem("");
    try { await action(); reload(); }
    catch (failure) { setProblem((failure as Error).message); }
  }

  // Urutan disimpan ulang untuk semua baris supaya nilai yang kembar ikut terurai.
  function move(index: number, step: number) {
    const next = [...(rows ?? [])];
    [next[index], next[index + step]] = [next[index + step], next[index]];
    void run(() => Promise.all(next.map((row, at) => update(row.id, { sortOrder: (at + 1) * 10 }))));
  }

  return <>
    <PageHeader title={screen.title}>
      {has(user, `${entities[entity].permission}:export`) && <a className="button outline" href={`/api/custom-export/${entity}`} download><Download /> Ekspor CSV</a>}
      {canEdit && <button type="button" className="button primary" onClick={() => setEditing("new")}><Plus /> Tambah field</button>}
    </PageHeader>
    <div className="tabs" role="tablist">
      {(Object.keys(entities) as CustomEntity[]).map((key) => <button key={key} type="button" role="tab" aria-selected={entity === key} onClick={() => setEntity(key)}>{entities[key].label}</button>)}
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!rows ? <EmptyState icon={SlidersHorizontal} title="Memuat field…" />
      : rows.length === 0 ? <EmptyState icon={SlidersHorizontal} title="Belum ada field tambahan" description={`Tambahkan isian sendiri untuk ${entities[entity].label.toLowerCase()} tanpa mengubah program.`} />
        : <DataTable rows={rows} title="Definisi custom field" columns={[
          { key: "label", label: "Label", render: (row) => row.label },
          { key: "key", label: "Kunci", render: (row) => <code>{row.key}</code> },
          { key: "type", label: "Tipe", render: (row) => types[row.type] ?? row.type },
          { key: "required", label: "Wajib", render: (row) => row.required ? "Ya" : "Tidak" },
          { key: "showInList", label: "Di daftar", render: (row) => row.showInList ? "Ya" : "Tidak" },
          { key: "active", label: "Status", render: (row) => <Status tone={row.active ? "good" : undefined}>{row.active ? "Aktif" : "Nonaktif"}</Status> },
          { key: "actions", label: "Aksi", render: (row) => {
            const index = rows.findIndex((entry) => entry.id === row.id);
            return canEdit ? <div className="inline-actions">
              <button type="button" className="button icon-button" aria-label={`Naikkan ${row.label}`} disabled={index === 0} onClick={() => move(index, -1)}><ArrowUp /></button>
              <button type="button" className="button icon-button" aria-label={`Turunkan ${row.label}`} disabled={index === rows.length - 1} onClick={() => move(index, 1)}><ArrowDown /></button>
              <button type="button" className="button" onClick={() => setEditing(row)}>Ubah</button>
              <button type="button" className="button" onClick={() => void run(() => update(row.id, { active: !row.active }))}>{row.active ? "Nonaktifkan" : "Aktifkan"}</button>
            </div> : "—";
          } },
        ]} />}
    {editing && <DefinitionDialog entity={entity} current={editing === "new" ? undefined : editing} nextOrder={((rows?.length ?? 0) + 1) * 10}
      onClose={() => setEditing(undefined)} onSaved={() => { setEditing(undefined); reload(); }} />}
  </>;
}

function DefinitionDialog({ entity, current, nextOrder, onClose, onSaved }: {
  entity: CustomEntity; current?: CustomDef; nextOrder: number; onClose: () => void; onSaved: () => void;
}) {
  const [label, setLabel] = useState(current?.label ?? "");
  const [key, setKey] = useState(current?.key ?? "");
  const [keyTouched, setKeyTouched] = useState(false);
  const [type, setType] = useState(current?.type ?? "text");
  const [linkEntity, setLinkEntity] = useState(current?.linkEntity || "party");
  const [options, setOptions] = useState((current?.options ?? []).join("\n"));
  const [required, setRequired] = useState(current?.required ?? false);
  const [showInList, setShowInList] = useState(current?.showInList ?? false);
  const [filterable, setFilterable] = useState(current?.filterable ?? false);
  const [preview, setPreview] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const choice = type === "select" || type === "multiselect";
  const list = options.split("\n").map((option) => option.trim()).filter(Boolean);

  async function save() {
    setBusy(true); setError("");
    const body = { label, required, showInList, filterable, options: choice ? list : [] };
    try {
      if (current) await api(`/custom-fields/${encodeURIComponent(current.id)}`, { method: "PUT", body: JSON.stringify(body) });
      else await api("/custom-fields", { method: "POST", body: JSON.stringify({ ...body, entity, key, type, linkEntity: type === "link" ? linkEntity : "", sortOrder: nextOrder }) });
      onSaved();
    } catch (failure) {
      setError((failure as Error).message);
      setBusy(false);
    }
  }

  return <dialog className="dialog" ref={(node) => { if (node && !node.open) node.showModal(); }} aria-label={current ? "Ubah field" : "Tambah field"}
    onCancel={(event) => { event.preventDefault(); onClose(); }}>
    <form onSubmit={(event) => { event.preventDefault(); void save(); }}>
      <header className="form-header">
        <h2>{current ? "Ubah field" : "Tambah field"}</h2>
        <button type="button" className="button icon-button" aria-label="Tutup" onClick={onClose}><X /></button>
      </header>
      <div className="form-fields">
        {error && <div className="form-message" role="alert">{error}</div>}
        <label className="form-field"><span>Label *</span>
          <input value={label} required maxLength={100} onChange={(event) => { setLabel(event.target.value); if (!current && !keyTouched) setKey(keyOf(event.target.value)); }} />
        </label>
        <label className="form-field"><span>Kunci *</span>
          <input value={key} required disabled={!!current} pattern="[a-z][a-z0-9_]{1,48}" onChange={(event) => { setKeyTouched(true); setKey(event.target.value); }} />
          <span className="form-note">Terkunci setelah disimpan.</span>
        </label>
        <div className="form-field"><span>Tipe *</span>
          <Select aria-label="Tipe" value={type} disabled={!!current} onChange={(event) => { setType(event.target.value); setPreview(undefined); }}>
            {Object.entries(types).map(([value, name]) => <option key={value} value={value}>{name}</option>)}
          </Select>
          <span className="form-note">Terkunci setelah disimpan.</span>
        </div>
        {type === "link" && <div className="form-field"><span>Tautan ke *</span>
          <Select aria-label="Tautan ke" value={linkEntity} disabled={!!current} onChange={(event) => { setLinkEntity(event.target.value); setPreview(undefined); }}>
            {Object.entries(entities).map(([value, entry]) => <option key={value} value={value}>{entry.label}</option>)}
          </Select>
        </div>}
        {choice && <label className="form-field wide"><span>Pilihan *</span>
          <textarea rows={4} value={options} required onChange={(event) => setOptions(event.target.value)} />
          <span className="form-note">Satu pilihan per baris.</span>
        </label>}
        <label className="form-field"><input type="checkbox" checked={required} onChange={(event) => setRequired(event.target.checked)} /><span>Wajib diisi</span></label>
        <label className="form-field"><input type="checkbox" checked={showInList} onChange={(event) => setShowInList(event.target.checked)} /><span>Tampil di daftar</span></label>
        <label className="form-field"><input type="checkbox" checked={filterable} onChange={(event) => setFilterable(event.target.checked)} /><span>Bisa difilter</span></label>
        <div className="form-field wide"><span>Pratinjau: {label || "Field baru"}{required ? " *" : ""}</span>
          <CustomControl key={type + linkEntity} value={preview} onChange={setPreview}
            def={{ id: "preview", entity, key, label: label || "Field baru", type, required: false, options: list, linkEntity, sortOrder: 0, showInList, filterable, active: true }} />
        </div>
      </div>
      <footer className="form-footer">
        <button type="button" className="button outline" onClick={onClose}>Batal</button>
        <button type="submit" className="button primary" disabled={busy}>{busy ? "Menyimpan…" : "Simpan"}</button>
      </footer>
    </form>
  </dialog>;
}
