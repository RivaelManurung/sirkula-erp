"use client";

import { useEffect, useState, useCallback } from "react";
import { DocumentForm, type Field } from "@/components/document-form";
import { str, type Row } from "@/components/resource-list";
import { DataTable, EmptyState } from "@/components/table";
import { Contact } from "lucide-react";
import { api } from "@/lib/api";
import { choices, field, idPath, pairs, withValues } from "@/lib/screen-fields";
import { Toast } from "@/components/toast";

const addressTypes: Record<string, string> = { billing: "Penagihan", shipping: "Pengiriman", other: "Lainnya" };

const tabs = {
  addresses: { label: "Alamat", endpoint: "addresses", fields: [
    field("label", "Label", { required: true }),
    field("addressType", "Jenis alamat", { kind: "select", required: true, value: "billing", options: choices(addressTypes) }),
    field("address", "Alamat", { kind: "textarea", required: true }),
    field("city", "Kota"), field("postalCode", "Kode pos"),
    field("isDefault", "Alamat utama", { kind: "check" }),
  ], columns: pairs({ label: "Label", addressType: "Jenis alamat", address: "Alamat", city: "Kota", postalCode: "Kode pos", isDefault: "Utama" }) },
  contacts: { label: "Narahubung", endpoint: "contacts", fields: [
    field("name", "Nama", { required: true }), field("roleTitle", "Jabatan"), field("phone", "Telepon"),
    field("email", "Email", { kind: "email" }), field("isPrimary", "Narahubung utama", { kind: "check" }),
  ], columns: pairs({ name: "Nama", roleTitle: "Jabatan", phone: "Telepon", email: "Email", isPrimary: "Utama" }) },
  bankAccounts: { label: "Rekening bank", endpoint: "bank-accounts", fields: [
    field("bankName", "Nama bank", { required: true }), field("accountNumber", "Nomor rekening", { required: true }),
    field("accountHolder", "Nama pemilik rekening", { required: true }), field("branchName", "Cabang bank"),
    field("isDefault", "Rekening utama", { kind: "check" }),
  ], columns: pairs({ bankName: "Bank", accountNumber: "Nomor rekening", accountHolder: "Pemilik rekening", branchName: "Cabang bank" }) },
} satisfies Record<string, { label: string; endpoint: string; fields: Field[]; columns: ReturnType<typeof pairs> }>;

type Tab = keyof typeof tabs;
type Action = { kind: "add" } | { kind: "edit" | "remove"; row: Row };

export function PartyDetails({ party, canCreate, canUpdate }: { party: Row; canCreate: boolean; canUpdate: boolean }) {
  const [tab, setTab] = useState<Tab>("addresses");
  const [result, setResult] = useState<{ endpoint: string; revision: number; rows?: Row[]; error?: string }>();
  const [revision, setRevision] = useState(0);
  const [action, setAction] = useState<Action>();
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const base = idPath("/parties", party);
  const isBank = tab === "bankAccounts";
  const section = tabs[tab];
  const endpoint = `${base}/${section.endpoint}`;
  const canEdit = canCreate || (!isBank && canUpdate);

  useEffect(() => {
    const controller = new AbortController();
    api<{ data: Row[] | null }>(endpoint, { signal: controller.signal })
      .then(({ data }) => {
        if (!controller.signal.aborted) setResult({ endpoint, revision, rows: data ?? [] });
      })
      .catch((error: Error) => {
        if (!controller.signal.aborted) setResult({ endpoint, revision, error: error.message });
      });
    return () => controller.abort();
  }, [endpoint, revision]);

  const current = result?.endpoint === endpoint && result.revision === revision ? result : undefined;
  const rows = current?.rows;
  const remove = action?.kind === "remove";
  const edit = action?.kind === "edit";
  const verb = remove ? isBank ? "Nonaktifkan" : "Hapus" : edit ? "Ubah" : "Tambah";
  const editRow = edit && tab === "addresses" && !Object.hasOwn(addressTypes, str(action.row, "addressType"))
    ? { ...action.row, addressType: "" } : edit ? action.row : undefined;

  return <section className="document-section">
    <nav className="tab-strip" aria-label="Rincian kontak">
      {(Object.keys(tabs) as Tab[]).map((key) => <button type="button" className="button" key={key}
        aria-current={key === tab ? "page" : undefined} onClick={() => { setTab(key); setNotice(""); }}>{tabs[key].label}</button>)}
    </nav>
    <div className="page-section"><h2>{section.label}</h2>
      {canEdit && <button type="button" className="button outline" onClick={() => { setNotice(""); setAction({ kind: "add" }); }}>Tambah {section.label.toLocaleLowerCase("id")}</button>}
    </div>
    <Toast message={notice} onShown={clearNotice} />
    {current?.error ? <p className="form-message" role="alert">{current.error}</p>
      : !rows ? <p className="muted" role="status">Memuat {section.label.toLocaleLowerCase("id")}…</p>
      : rows.length ? <DataTable<Row> rows={rows} title={section.label} columns={[
        ...section.columns.map((column) => ({ ...column, render: (row: Row) => {
          if (column.key === "addressType") {
            const type = str(row, column.key);
            return type === "tax" ? "Pajak" : addressTypes[type] ?? "—";
          }
          if (typeof row[column.key] === "boolean") return row[column.key] ? "Ya" : "Tidak";
          return str(row, column.key) || "—";
        } })),
        ...(canEdit ? [{ key: "actions", label: "Aksi", render: (row: Row) => <span className="inline-actions">
          <button type="button" className="button" onClick={() => setAction({ kind: "edit", row })}>Ubah</button>
          <button type="button" className="button" onClick={() => setAction({ kind: "remove", row })}>{isBank ? "Nonaktifkan" : "Hapus"}</button>
        </span> }] : []),
      ]} /> : <EmptyState icon={Contact} title={`Belum ada ${section.label.toLocaleLowerCase("id")}`} />}
    {action && <DocumentForm title={`${verb} ${section.label.toLocaleLowerCase("id")}`} submitLabel={verb}
      description={isBank ? "Perubahan rekening mengikuti alur persetujuan." : remove ? "Data ini akan dihapus dari kontak." : undefined}
      fields={remove ? [] : withValues(section.fields, editRow)}
      onClose={() => setAction(undefined)}
      onSave={async (values) => {
        const itemPath = action.kind === "add" ? endpoint : idPath(endpoint, action.row);
        if (isBank && remove) {
          await api(`${itemPath}/deactivate`, { method: "POST" });
        } else {
          await api(itemPath, {
            method: remove ? "DELETE" : edit ? "PUT" : "POST",
            body: remove ? undefined : JSON.stringify({ ...values, ...(isBank && action.kind === "edit" ? { version: action.row.version } : {}) }),
          });
        }
        setAction(undefined);
        setNotice(isBank ? "Permintaan perubahan rekening dikirim." : remove ? "Data dihapus." : "Data disimpan.");
        setRevision((value) => value + 1);
      }} />}
  </section>;
}
