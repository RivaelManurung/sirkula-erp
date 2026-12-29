"use client";

import { useEffect, useState, useCallback } from "react";
import { ArrowUp, CircleAlert, FileText, Plus, ShieldAlert } from "lucide-react";
import { DocumentForm } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { docLabel, printDocTypes } from "./labels";
import { Toast } from "@/components/toast";

type PrintColumn = { key: string; label: string; visible: boolean };
type Template = {
  id: string; docType: string; name: string; headerHtml: string; columnsJson: PrintColumn[];
  footerNotes: string; signers: string; isDefault: boolean; active: boolean;
};

const defaultColumns: PrintColumn[] = [
  { key: "no", label: "No", visible: true }, { key: "description", label: "Uraian", visible: true },
  { key: "qty", label: "Jumlah", visible: true }, { key: "unit", label: "Satuan", visible: true },
  { key: "price", label: "Harga", visible: true }, { key: "total", label: "Total", visible: true },
];
const columnNames: Record<string, string> = Object.fromEntries(defaultColumns.map((c) => [c.key, c.label]));
const mergeFields = "{{nomor}} {{tanggal}} {{pihak}} {{total}} {{terbilang}} {{cabang}} {{perusahaan}} {{dibuat_oleh}} {{disetujui_oleh}}";
const noPriceTypes = ["delivery_note", "sales_return"];

const escapeText = (value: string) => value.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

/** Pratinjau dirender di iframe sandbox tanpa skrip maupun sumber luar. */
function previewDocument(t: Template) {
  const cols = (t.columnsJson.length ? t.columnsJson : defaultColumns)
    .filter((c) => c.visible && !(noPriceTypes.includes(t.docType) && (c.key === "price" || c.key === "total")));
  return `<!DOCTYPE html><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">`
    + `<style>body{font:12px Arial,sans-serif;color:#111;margin:16px}table{width:100%;border-collapse:collapse;margin:10px 0}th,td{border:1px solid #999;padding:4px 6px;text-align:left}</style>`
    + t.headerHtml
    + `<table><tr>${cols.map((c) => `<th>${escapeText(c.label)}</th>`).join("")}</tr><tr>${cols.map(() => "<td>…</td>").join("")}</tr></table>`
    + `<div style="white-space:pre-line;font-style:italic">${escapeText(t.footerNotes)}</div>`
    + `<div style="display:flex;gap:24px;margin-top:20px;text-align:center">${(t.signers || "").split("\n").filter((line) => line.trim()).map((line) => {
      const [label, name = ""] = line.split("|");
      return `<div style="width:150px">${escapeText(label.trim())}<div style="height:36px;border-bottom:1px solid #111"></div>${escapeText(name.trim())}</div>`;
    }).join("")}</div>`;
}

export function PrintTemplatesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Template[]>();
  const [editing, setEditing] = useState<Template | "new">();
  const [columns, setColumns] = useState<PrintColumn[]>(defaultColumns);
  const [preview, setPreview] = useState<Template>();
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Template[] }>("/print-templates")
      .then((r) => { setRows(r.data); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat template."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, "admin_settings:create");
  const current = editing === "new" || !editing ? undefined : editing;

  function open(t: Template | "new") {
    setColumns(t !== "new" && t.columnsJson.length ? t.columnsJson : defaultColumns);
    setEditing(t);
  }
  const patch = (index: number, change: Partial<PrintColumn>) =>
    setColumns((list) => list.map((c, i) => i === index ? { ...c, ...change } : c));
  const moveUp = (index: number) =>
    setColumns((list) => list.map((c, i) => i === index - 1 ? list[index] : i === index ? list[index - 1] : c));

  const columnEditor = () => <div className="form-field" role="group" aria-label="Kolom tabel">
    <span>Kolom tabel</span>
    {columns.map((c, index) => <div key={c.key} className="inline-actions">
      <label className="form-choice">
        <input type="checkbox" checked={c.visible} disabled={c.key === "description"} onChange={(e) => patch(index, { visible: e.target.checked })} />
        {columnNames[c.key] ?? c.key}
      </label>
      <input aria-label={`Judul kolom ${columnNames[c.key] ?? c.key}`} value={c.label} maxLength={40} onChange={(e) => patch(index, { label: e.target.value })} />
      <button type="button" className="button icon-button" aria-label={`Naikkan kolom ${columnNames[c.key] ?? c.key}`} disabled={index === 0} onClick={() => moveUp(index)}><ArrowUp size={14} /></button>
    </div>)}
    <span className="form-note">Harga dan total tidak pernah tampil pada surat jalan dan retur penjualan.</span>
  </div>;

  return <>
    <PageHeader title={screen.title}>
      {canEdit && <button type="button" className="button primary" onClick={() => open("new")}><Plus size={15} /> Tambah Template</button>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat template…" />
      : rows.length === 0 ? <EmptyState icon={FileText} title="Belum ada template" description="Tanpa template, dokumen dicetak dengan tata letak bawaan." />
        : <DataTable rows={rows} title="Template cetak" columns={[
          { key: "docType", label: "Jenis dokumen", render: (r) => docLabel(r.docType) },
          { key: "name", label: "Nama", render: (r) => r.name },
          { key: "isDefault", label: "Bawaan", render: (r) => r.isDefault ? "Ya" : "Tidak" },
          { key: "active", label: "Status", render: (r) => <Status tone={r.active ? "good" : undefined}>{r.active ? "Aktif" : "Nonaktif"}</Status> },
          { key: "headerHtml", label: "Aksi", render: (r) => <span className="inline-actions">
            <button type="button" className="button" onClick={() => setPreview(r)}>Pratinjau</button>
            {canEdit && <button type="button" className="button" onClick={() => open(r)}>Ubah</button>}
          </span> },
        ]} />}
    {preview && <section className="summary" style={{ margin: 16 }}>
      <div className="inline-actions">
        <strong>Pratinjau: {preview.name}</strong>
        <button type="button" className="button" onClick={() => setPreview(undefined)}>Tutup</button>
      </div>
      <iframe title="Pratinjau template" sandbox="" srcDoc={previewDocument(preview)} style={{ width: "100%", height: 280, border: 0, background: "#fff" }} />
    </section>}
    {editing && <DocumentForm
      title={current ? "Ubah Template" : "Tambah Template"}
      fields={[
        ...(current ? [] : [{ name: "docType", label: "Jenis dokumen", kind: "select" as const, required: true, options: printDocTypes.map((v) => ({ value: v, label: docLabel(v) })) }]),
        { name: "name", label: "Nama template", required: true, value: current?.name },
        { name: "headerHtml", label: "Kop tambahan", kind: "textarea", value: current?.headerHtml, hint: `Boleh memakai <b>, <p>, <br>. Kolom isian: ${mergeFields}` },
        { name: "columns", label: "Kolom tabel", render: columnEditor },
        { name: "footerNotes", label: "Catatan kaki", kind: "textarea", value: current?.footerNotes },
        { name: "signers", label: "Tanda tangan", kind: "textarea", value: current?.signers, hint: "Satu kotak per baris: Jabatan | Nama. Contoh: Dibuat oleh | {{dibuat_oleh}}. Kosongkan untuk tata letak bawaan." },
        { name: "isDefault", label: "Pakai sebagai bawaan", kind: "check", value: current?.isDefault ?? true },
        { name: "active", label: "Aktif", kind: "check", value: current?.active ?? true },
      ]}
      onClose={() => setEditing(undefined)}
      onSave={async ({ columns: _unused, ...values }) => {
        await api(current ? `/print-templates/${encodeURIComponent(current.id)}` : "/print-templates",
          { method: current ? "PUT" : "POST", body: JSON.stringify({ ...values, columnsJson: columns }) });
        setEditing(undefined);
        setPreview(undefined);
        setNotice("Template tersimpan.");
        setRevision((v) => v + 1);
      }}
    />}
  </>;
}
