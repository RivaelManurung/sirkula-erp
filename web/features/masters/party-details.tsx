"use client";

import { useEffect, useState } from "react";
import { DocumentForm, type Field } from "@/components/document-form";
import { str, type Row } from "@/components/resource-list";
import { DataTable, EmptyState } from "@/components/table";
import { Contact } from "lucide-react";
import { api } from "@/lib/api";
import { field, idPath, pairs, withValues } from "@/lib/screen-fields";

const tabs = {
  addresses: { label: "Alamat", endpoint: "addresses", fields: [
    field("label", "Label", { required: true }),
    field("addressType", "Jenis alamat", { kind: "select", value: "billing", options: [
      { value: "billing", label: "Penagihan" }, { value: "shipping", label: "Pengiriman" },
    ] }),
    field("address", "Alamat", { kind: "textarea", required: true }),
    field("city", "Kota"), field("postalCode", "Kode pos"), field("isDefault", "Alamat utama", { kind: "check" }),
  ], columns: pairs({ label: "Label", address: "Alamat", city: "Kota", postalCode: "Kode pos" }) },
  contacts: { label: "Narahubung", endpoint: "contacts", fields: [
    field("name", "Nama", { required: true }), field("roleTitle", "Jabatan"), field("phone", "Telepon"),
    field("email", "Email", { kind: "email" }), field("isPrimary", "Narahubung utama", { kind: "check" }),
  ], columns: pairs({ name: "Nama", roleTitle: "Jabatan", phone: "Telepon", email: "Email" }) },
  bankAccounts: { label: "Rekening bank", endpoint: "bank-accounts", fields: [
    field("bankName", "Nama bank", { required: true }), field("accountNumber", "Nomor rekening", { required: true }),
    field("accountHolder", "Nama pemilik rekening", { required: true }), field("branchName", "Cabang bank"),
    field("isDefault", "Rekening utama", { kind: "check" }),
  ], columns: pairs({ bankName: "Bank", accountNumber: "Nomor rekening", accountHolder: "Pemilik rekening", branchName: "Cabang bank" }) },
} satisfies Record<string, { label: string; endpoint: string; fields: Field[]; columns: ReturnType<typeof pairs> }>;

type Tab = keyof typeof tabs;
type Action = { kind: "add" } | { kind: "edit" | "remove"; row: Row };

export function PartyDetails({ party, canEdit, reload }: { party: Row; canEdit: boolean; reload: () => Promise<void> }) {
  const [tab, setTab] = useState<Tab>("addresses");
  const [bankRows, setBankRows] = useState<Row[]>();
  const [bankError, setBankError] = useState("");
  const [revision, setRevision] = useState(0);
  const [action, setAction] = useState<Action>();
  const [notice, setNotice] = useState("");
  const base = idPath("/parties", party);
  const isBank = tab === "bankAccounts";
  const section = tabs[tab];
  const endpoint = `${base}/${section.endpoint}`;

  useEffect(() => {
    if (!isBank) return;
    const controller = new AbortController();
    api<{ data: Row[] | null }>(`${base}/bank-accounts`, { signal: controller.signal })
      .then(({ data }) => {
        if (controller.signal.aborted) return;
        setBankRows(data ?? []);
        setBankError("");
      })
      .catch((error: Error) => { if (!controller.signal.aborted) setBankError(error.message); });
    return () => controller.abort();
  }, [base, isBank, revision]);

  const rows = isBank ? bankRows : (Array.isArray(party[tab]) ? party[tab] as Row[] : []);
  const remove = action?.kind === "remove";
  const edit = action?.kind === "edit";
  const verb = remove ? isBank ? "Nonaktifkan" : "Hapus" : edit ? "Ubah" : "Tambah";

  return <section className="document-section">
    <nav className="tab-strip" aria-label="Rincian kontak">
      {(Object.keys(tabs) as Tab[]).map((key) => <button type="button" className="button" key={key}
        aria-current={key === tab ? "page" : undefined} onClick={() => { setTab(key); setNotice(""); }}>{tabs[key].label}</button>)}
    </nav>
    <div className="page-section"><h2>{section.label}</h2>
      {canEdit && <button type="button" className="button outline" onClick={() => { setNotice(""); setAction({ kind: "add" }); }}>Tambah {section.label.toLocaleLowerCase("id")}</button>}
    </div>
    {notice && <p className="notice" role="status">{notice}</p>}
    {isBank && bankError ? <p className="form-message" role="alert">{bankError}</p>
      : !rows ? <p className="muted" role="status">Memuat rekening bank…</p>
      : rows.length ? <DataTable<Row> rows={rows} title={section.label} columns={[
        ...section.columns.map((column) => ({ ...column, render: (row: Row) => str(row, column.key) || "—" })),
        ...(canEdit ? [{ key: "actions", label: "Aksi", render: (row: Row) => <span className="inline-actions">
          {isBank && <button type="button" className="button" onClick={() => setAction({ kind: "edit", row })}>Ubah</button>}
          <button type="button" className="button" onClick={() => setAction({ kind: "remove", row })}>{isBank ? "Nonaktifkan" : "Hapus"}</button>
        </span> }] : []),
      ]} /> : <EmptyState icon={Contact} title={`Belum ada ${section.label.toLocaleLowerCase("id")}`} />}
    {action && <DocumentForm title={`${verb} ${section.label.toLocaleLowerCase("id")}`} submitLabel={verb}
      description={isBank ? "Perubahan rekening mengikuti alur persetujuan." : remove ? "Data ini akan dihapus dari kontak." : undefined}
      fields={remove ? [] : withValues(section.fields, action.kind === "add" ? undefined : action.row)}
      onClose={() => setAction(undefined)}
      onSave={async (values) => {
        const itemPath = action.kind === "add" ? endpoint : idPath(endpoint, action.row);
        if (isBank && remove) {
          await api(`${itemPath}/deactivate`, { method: "POST" });
        } else {
          await api(itemPath, {
            method: remove ? "DELETE" : edit ? "PUT" : "POST",
            body: remove ? undefined : JSON.stringify({ ...values, ...(action.kind === "edit" ? { version: action.row.version } : {}) }),
          });
        }
        setAction(undefined);
        setNotice(isBank ? "Permintaan perubahan rekening dikirim." : remove ? "Data dihapus." : "Data disimpan.");
        if (isBank) setRevision((value) => value + 1);
        else await reload();
      }} />}
  </section>;
}
