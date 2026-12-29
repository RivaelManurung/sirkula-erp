"use client";

import { useEffect, useState, useCallback } from "react";
import { CircleAlert, FolderTree, Plus, ShieldAlert } from "lucide-react";
import { DocumentForm, type Field } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, has } from "@/lib/api";
import { assetMethodLabels, fiscalGroupLabels } from "@/lib/asset-budget-labels";
import { screens } from "@/lib/navigation";
import { accountOptions, type Account } from "./shared";
import { Toast } from "@/components/toast";

type Category = {
  id: string;
  code: string;
  name: string;
  assetAccountId: string;
  assetAccountName: string;
  accumDepAccountId: string;
  accumDepAccountName: string;
  depExpenseAccountId: string;
  depExpenseAccountName: string;
  defaultUsefulLifeMonths: number;
  defaultMethod: string;
  fiscalGroup: string;
  active: boolean;
};

const toOptions = (labels: Record<string, string>) => Object.entries(labels).map(([value, label]) => ({ value, label }));

export function AssetCategoriesScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Category[]>();
  const [accounts, setAccounts] = useState<Account[]>([]);
  // null = form tertutup; "new" = tambah.
  const [editing, setEditing] = useState<Category | "new" | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Account[] }>("/accounts").then((r) => setAccounts(r.data)).catch((e: Error) => setProblem(e.message));
  }, []);

  useEffect(() => {
    api<{ data: Category[] }>("/asset-categories")
      .then((r) => { setRows(r.data); setProblem(""); })
      .catch((e: Error) => { setRows([]); setProblem(e.message); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "accounting:create");

  const current = editing === "new" ? undefined : editing ?? undefined;
  const fields: Field[] = [
    { name: "code", label: "Kode", required: true, value: current?.code },
    { name: "name", label: "Nama kategori", required: true, value: current?.name },
    { name: "assetAccountId", label: "Akun aset tetap", kind: "select", required: true, value: current?.assetAccountId,
      options: accountOptions(accounts, (a) => a.accountType === "fixed_asset") },
    { name: "accumDepAccountId", label: "Akun akumulasi penyusutan", kind: "select", required: true, value: current?.accumDepAccountId,
      options: accountOptions(accounts, (a) => a.accountType === "accumulated_depreciation") },
    { name: "depExpenseAccountId", label: "Akun beban penyusutan", kind: "select", required: true, value: current?.depExpenseAccountId,
      options: accountOptions(accounts, (a) => a.rootType === "expense") },
    { name: "defaultUsefulLifeMonths", label: "Umur manfaat bawaan (bulan)", kind: "integer", min: 0, max: 1200, required: true, value: current?.defaultUsefulLifeMonths ?? 48 },
    { name: "defaultMethod", label: "Metode bawaan", kind: "select", required: true, value: current?.defaultMethod ?? "straight_line", options: toOptions(assetMethodLabels) },
    { name: "fiscalGroup", label: "Kelompok fiskal", kind: "select", required: true, value: current?.fiscalGroup ?? "kelompok_1", options: toOptions(fiscalGroupLabels) },
    { name: "active", label: "Aktif", kind: "check", value: current?.active ?? true },
  ];

  return <>
    <PageHeader title={screen.title}>
      {canCreate && <button type="button" className="button primary" onClick={() => setEditing("new")}><Plus size={15} /> Tambah Kategori</button>}
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat kategori aset…" />
      : rows.length === 0 ? <EmptyState icon={FolderTree} title="Belum ada kategori aset" description="Tambahkan kategori beserta akun dan kelompok penyusutan fiskalnya." />
        : <DataTable listTools
            rows={rows}
            title="Kategori Aset Tetap"
            columns={[
              { key: "code", label: "Kode", render: (r) => r.code },
              { key: "name", label: "Nama", render: (r) => r.name },
              { key: "assetAccountName", label: "Akun Aset", render: (r) => r.assetAccountName },
              { key: "accumDepAccountName", label: "Akun Akumulasi", render: (r) => r.accumDepAccountName },
              { key: "depExpenseAccountName", label: "Akun Beban", render: (r) => r.depExpenseAccountName },
              { key: "defaultUsefulLifeMonths", label: "Umur (bln)", numeric: true, render: (r) => r.defaultUsefulLifeMonths },
              { key: "defaultMethod", label: "Metode", render: (r) => assetMethodLabels[r.defaultMethod] ?? r.defaultMethod },
              { key: "fiscalGroup", label: "Kelompok Fiskal", render: (r) => fiscalGroupLabels[r.fiscalGroup] ?? r.fiscalGroup },
              { key: "active", label: "Status", render: (r) => r.active ? <Status tone="good">Aktif</Status> : <Status tone="bad">Nonaktif</Status> },
              { key: "actions", label: "Aksi", render: (r) => canCreate
                ? <button type="button" className="button" onClick={() => setEditing(r)}>Ubah</button> : "—" },
            ]}
          />}

    {editing && <DocumentForm
      title={current ? `Ubah Kategori ${current.code}` : "Tambah Kategori Aset"}
      fields={fields}
      onClose={() => setEditing(null)}
      onSave={async (values) => {
        await api(current ? `/asset-categories/${encodeURIComponent(current.id)}` : "/asset-categories", {
          method: current ? "PUT" : "POST",
          body: JSON.stringify(values),
        });
        setEditing(null);
        setNotice("Kategori aset disimpan.");
        setRevision((x) => x + 1);
      }}
    />}
  </>;
}
