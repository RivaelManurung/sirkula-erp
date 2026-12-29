"use client";

import { accountRoles, displayCode } from "@/lib/display-labels";
import { validateTaxIds } from "@/lib/tax-id-fields";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect, useState, type FormEvent } from "react";
import { Calculator } from "lucide-react";
import { api, apiAll, has, type Named } from "@/lib/api";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { choices, field, idPath, options, pairs, q, reason, statusColumn, withValues } from "@/lib/screen-fields";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { PageHeader } from "@/components/page-header";
import { Status } from "@/components/table";
import { DateInput } from "@/components/date-input";
import { Dialog } from "@/components/dialog";
import { Select } from "@/components/select";
import { DecimalInput } from "@/features/purchasing/decimal-input";
import { CustomFieldsInput, useCustomColumns, useHasCustomFields, withCustomValues } from "@/components/custom-fields";
import { PartyDetails } from "./party-details";
import { PartyPeople } from "./party-people";
import { WarehouseTree } from "@/features/masters/warehouse-tree";
import { AccountTree } from "@/features/masters/account-tree";

function findScreen(path: string) {
  return screens.find((item) => item.path === path)!;
}

const activeStatuses = { true: "Aktif", false: "Nonaktif" };

const dueBases: Record<string, string> = { invoice_date: "tanggal faktur", end_of_month: "akhir bulan" };

async function accountOptions(query: string) {
  const { data } = await apiAll<Row>(`/accounts?${query}`);
  return data.map((item) => ({ value: item.id, label: `${str(item, "code")} — ${str(item, "name")}` }));
}

// Kunci lingkup "transaction" adalah modul; lingkup lain merujuk kategori barang atau kontak.
const transactionKeys: Record<string, string> = {
  inventory: "Persediaan", sales: "Penjualan", purchasing: "Pembelian", payroll: "Penggajian",
  marketplace: "Marketplace", assets: "Aset tetap", petty_cash: "Kas kecil", closing: "Tutup buku", default: "Bawaan",
  finance: "Keuangan", production: "Produksi", fx: "Selisih kurs", bad_debt: "Penghapusan piutang", pos: "Kasir",
  cash_bank: "Kas dan bank", tax: "Pajak",
};

async function scopeTargets() {
  const load = async (path: string) => (await apiAll<Row>(path).catch(() => ({ data: [] as Row[] }))).data;
  const [categories, parties] = await Promise.all([load("/item-categories"), load("/parties")]);
  return [
    ...Object.entries(transactionKeys).map(([key, label]) => ({ value: `transaction:${key}`, label: `Transaksi — ${label}` })),
    ...categories.map((item) => ({ value: `item_category:${item.id}`, label: `Kategori — ${str(item, "name")}` })),
    ...parties.map((item) => ({ value: `party:${item.id}`, label: `Kontak — ${str(item, "name")}` })),
  ];
}

async function namedScopes(rows: Row[]) {
  const names = new Map((await scopeTargets()).map((item) => [item.value, item.label.slice(item.label.indexOf(" — ") + 3)]));
  return rows.map((row) => ({
    ...row,
    scopeName: names.get(`${row.scopeType}:${row.scopeKey}`) ?? (row.scopeType === "transaction" ? "Transaksi lainnya" : "—"),
  }));
}

export function FiscalYearsScreen() {
  const user = useSession();
  const canEdit = has(user, "accounting:create");
  const screen = findScreen("/finance/fiscal-years");
  const statuses = { open: "Terbuka", closed: "Ditutup" };
  return <ResourceList screen={screen} config={{
    endpoint: "/fiscal-years", item: "Tahun buku",
    columns: [
      ...pairs({ code: "Kode", name: "Nama", startDate: "Mulai", endDate: "Selesai" }),
      statusColumn("status", "Status", statuses, ["open"], [], ["closed"]),
    ],
    filters: [q("Cari kode atau nama"), { key: "status", label: "Semua status", options: choices(statuses) }],
    create: canEdit ? () => ({
      title: "Tambah tahun buku", path: "/fiscal-years",
      fields: [
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("startDate", "Tanggal mulai", { kind: "date", required: true }),
        field("endDate", "Tanggal selesai", { kind: "date", required: true }),
      ],
    }) : undefined,
    actions: (row) => canEdit ? [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah tahun buku", path: idPath("/fiscal-years", row), method: "PUT",
        fields: [
          field("name", "Nama", { required: true, value: str(row, "name") }),
          field("status", "Status", { kind: "select", required: true, options: choices(statuses), value: str(row, "status") }),
        ],
      }),
    }] : [],
  }} />;
}

const accountReports = ["/finance/trial-balance", "/finance/general-ledger", "/finance/balance-sheet", "/finance/income-statement", "/finance/cash-flow", "/purchasing/ap-aging", "/sales/ar-aging"];

export function AccountsScreen() {
  const user = useSession();
  const asTable = useSearchParams().get("bentuk") === "tabel";
  const reports = accountReports.map(findScreen).filter((item) => item && (item.permissions ?? []).some((permission) => has(user, permission)));
  const canEdit = has(user, "accounting:create");
  const screen = findScreen("/finance/accounts");
  const rootTypes = { asset: "Aset", liability: "Kewajiban", equity: "Ekuitas", income: "Pendapatan", expense: "Beban" };
  const accountTypes: Record<string, string> = { cash: "Kas", bank: "Bank", receivable: "Piutang", payable: "Utang", advance_supplier: "Uang muka pemasok", advance_customer: "Uang muka pelanggan", stock: "Persediaan", stock_transit: "Persediaan transit", grni: "Diterima belum ditagih", tax_input: "Pajak masukan", tax_output: "Pajak keluaran", tax_prepaid: "Pajak dibayar dimuka", tax_payable: "Utang pajak", fixed_asset: "Aset tetap", accumulated_depreciation: "Akumulasi penyusutan", interbranch: "Antar cabang", equity: "Ekuitas", retained_earnings: "Laba ditahan", opening_clearing: "Kliring saldo awal", revenue: "Pendapatan", expense: "Beban", cogs: "Harga pokok", rounding: "Pembulatan", other: "Lainnya" };
  const columns = [
    ...pairs({ code: "Kode", name: "Nama" }),
      { key: "rootType", label: "Kelompok", render: (row: Record<string, unknown>) => rootTypes[row.rootType as keyof typeof rootTypes] ?? String(row.rootType) },
      { key: "accountType", label: "Tipe", render: (row: Record<string, unknown>) => accountTypes[String(row.accountType)] ?? String(row.accountType) },
      ...pairs({ currency: "Mata uang" }),
    { key: "isGroup", label: "Grup", render: (row: Row) => row.isGroup ? "Grup" : "Akun" },
    statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
  ];
  return <ResourceList screen={screen} config={{
    endpoint: "/accounts", item: "Akun", exportEntity: "accounts", importKind: "accounts",
    columns,
    renderRows: asTable ? undefined : (rows, open) => <AccountTree rows={rows} onOpen={open} />,
    headerAction: () => <>
      <Link className="button outline" href={asTable ? "/finance/accounts" : "/finance/accounts?bentuk=tabel"}>{asTable ? "Tampilan pohon" : "Tampilan tabel"}</Link>
      <details className="menu">
        <summary className="button outline">Lihat</summary>
        <div className="popover">{reports.map((item) => <Link key={item.path} href={item.path}>{item.title}</Link>)}</div>
      </details>
    </>,
    filters: [
      q("Cari kode atau nama"),
      { key: "rootType", label: "Semua kelompok", options: choices(rootTypes) },
      { key: "active", label: "Semua status", options: choices(activeStatuses) },
    ],
    create: canEdit ? async () => {
      const groupOptions = await accountOptions("isGroup=true");
      return {
        title: "Tambah akun", path: "/accounts",
        fields: [
          field("code", "Kode", { required: true }),
          field("name", "Nama", { required: true }),
          field("parentId", "Induk (grup)", { kind: "select", options: groupOptions }),
          field("rootType", "Kelompok", { kind: "select", required: true, options: choices(rootTypes) }),
          field("accountType", "Tipe akun", { kind: "select", required: true, options: choices(accountTypes), value: "other" }),
          field("isGroup", "Akun grup (tidak bisa dijurnal)", { kind: "check" }),
          field("currency", "Mata uang", { value: "IDR" }),
        ],
      };
    } : undefined,
    actions: (row) => canEdit ? [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah akun", path: idPath("/accounts", row), method: "PUT",
        fields: [
          field("name", "Nama", { required: true, value: str(row, "name") }),
          field("active", "Aktif", { kind: "check", value: row.active === true }),
          field("frozen", "Beku", { kind: "check", value: row.frozen === true }),
        ],
      }),
    }] : [],
  }} />;
}

export function DimensionsScreen() {
  const user = useSession();
  const canEdit = has(user, "accounting:create");
  const screen = findScreen("/finance/dimensions");
  const kinds = { department: "Departemen", project: "Proyek" };
  return <ResourceList screen={screen} config={{
    endpoint: "/dimensions", item: "Dimensi",
    columns: [
      ...pairs({ code: "Kode", name: "Nama" }),
      { key: "kind", label: "Jenis", render: (row: Row) => kinds[str(row, "kind") as keyof typeof kinds] ?? str(row, "kind") },
      statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
    ],
    filters: [q("Cari kode atau nama"), { key: "kind", label: "Semua jenis", options: choices(kinds) }],
    create: canEdit ? () => ({
      title: "Tambah dimensi", path: "/dimensions",
      fields: [
        field("kind", "Jenis", { kind: "select", required: true, options: choices(kinds) }),
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("active", "Aktif", { kind: "check", value: true }),
      ],
    }) : undefined,
    actions: (row) => canEdit ? [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah dimensi", path: idPath("/dimensions", row), method: "PUT",
        fields: [
          field("name", "Nama", { required: true, value: str(row, "name") }),
          field("active", "Aktif", { kind: "check", value: row.active === true }),
        ],
      }),
    }] : [],
  }} />;
}

export function AccountMappingsScreen() {
  const user = useSession();
  const canEdit = has(user, "accounting:create");
  const screen = findScreen("/finance/account-mappings");
  const scopeTypes = { transaction: "Transaksi", item_category: "Kategori barang", party: "Kontak" };
  return <ResourceList screen={screen} config={{
    endpoint: "/account-mappings", item: "Pemetaan akun",
    enrich: namedScopes,
    columns: [
      { key: "scopeType", label: "Lingkup", render: (r: Row) => scopeTypes[str(r, "scopeType") as keyof typeof scopeTypes] ?? "—" },
      ...pairs({ scopeName: "Berlaku untuk" }),
      { key: "mappingKey", label: "Peran akun", render: (row) => accountRoles[str(row, "mappingKey")] ?? "Peran lainnya" },
      ...pairs({ accountCode: "Kode akun", accountName: "Nama akun" }),
    ],
    filters: [{ key: "scopeType", label: "Semua lingkup", options: choices(scopeTypes) }],
    create: canEdit ? async () => {
      const [accounts, targets] = await Promise.all([accountOptions("isGroup=false&active=true"), scopeTargets()]);
      return {
        title: "Atur pemetaan akun", path: "/account-mappings", method: "PUT",
        fields: [
          field("scope", "Berlaku untuk", { kind: "select", required: true, options: targets }),
          field("mappingKey", "Peran akun", { kind: "select", options: [...choices(accountRoles), { value: "custom", label: "Peran lainnya" }], required: true }),
          field("accountId", "Akun", { kind: "select", required: true, options: accounts }),
          reason(), field("customMappingKey", "Kode peran lainnya", { section: "Peran lainnya" }),
        ],
        mapValues: ({ scope, customMappingKey, ...values }) => {
          if (values.mappingKey === "custom") {
            if (!customMappingKey) throw new Error("Isi kode peran akun lainnya.");
            values.mappingKey = customMappingKey;
          }
          const [scopeType, scopeKey] = String(scope).split(":");
          return { ...values, scopeType, scopeKey };
        },
      };
    } : undefined,
  }} />;
}

export function TaxCodesScreen() {
  const user = useSession();
  const canEdit = has(user, ["tax:create", "accounting:create"]);
  const screen = findScreen("/tax/codes");
  const [showCalc, setShowCalc] = useState(false);
  const [calcResult, setCalcResult] = useState<Record<string, unknown> | null>(null);
  const [calcError, setCalcError] = useState("");
  const treatments = { taxable: "Kena pajak", zero_rated: "Tarif 0%", exempt: "Dibebaskan", non_object: "Bukan objek" };

  const [calcAmount, setCalcAmount] = useState("1000000.00");
  const [taxCodes, setTaxCodes] = useState<Row[]>([]);
  const [codesRevision, setCodesRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    apiAll<Row>("/tax-codes", { signal: controller.signal }).then((result) => setTaxCodes(result.data))
      .catch((error: Error) => { if (!controller.signal.aborted) setCalcError(error.message); });
    return () => controller.abort();
  }, [codesRevision]);

  async function runCalc(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setCalcError("");
    setCalcResult(null);
    const fd = new FormData(event.currentTarget);
    try {
      const { data } = await api<{ data: Record<string, unknown> }>("/tax/calculate", {
        method: "POST",
        body: JSON.stringify({
          taxCode: String(fd.get("taxCode") ?? "").trim(),
          referenceDate: String(fd.get("referenceDate") ?? "").trim(),
          amount: calcAmount,
          priceInclusive: fd.has("priceInclusive"),
        }),
      });
      setCalcResult(data);
    } catch (err) {
      setCalcError((err as Error).message);
    }
  }

  return <>
    <ResourceList screen={screen} config={{
      endpoint: "/tax-codes", item: "Kode pajak",
      toolbar: <div className="filters"><button type="button" className="button" onClick={() => setShowCalc(true)}><Calculator /> Simulasi pajak</button></div>,
      columns: [
        { key: "code", label: "Kode", render: (row) => displayCode(str(row, "code")) },
        ...pairs({ name: "Nama" }),
        { key: "taxKind", label: "Jenis", render: (r: Row) => str(r, "taxKind").toLocaleUpperCase("id") },
        { key: "treatment", label: "Perlakuan", render: (r: Row) => treatments[str(r, "treatment") as keyof typeof treatments] ?? str(r, "treatment") },
        { key: "verified", label: "Verifikasi", render: (r: Row) => <Status tone={r.verified ? "good" : "warn"}>{r.verified ? "Terverifikasi" : "Belum diverifikasi"}</Status> },
        statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
      ],
      filters: [q("Cari kode atau nama")],
      create: canEdit ? () => ({
        title: "Tambah kode pajak", path: "/tax-codes",
        fields: [
          field("code", "Kode", { required: true }),
          field("name", "Nama", { required: true }),
          field("taxKind", "Jenis pajak", { required: true, value: "ppn" }),
          field("treatment", "Perlakuan", { kind: "select", required: true, options: choices(treatments) }),
          field("priceInclusive", "Termasuk harga", { kind: "check" }),
          field("partyCategory", "Kategori pihak"),
          field("itemCategory", "Kategori barang"),
          field("active", "Aktif", { kind: "check", value: true }),
        ],
      }) : undefined,
      actions: (row) => canEdit ? [
        {
          label: "Tambah tarif bertanggal",
          edit: () => ({
            title: `Tarif baru — ${str(row, "code")}`,
            path: `${idPath("/tax-codes", row)}/rates`,
            fields: [
              field("ratePercent", "Tarif (%)", { required: true, hint: "Contoh: 12 atau 11" }),
              field("dppNumerator", "Pembilang DPP", { kind: "integer", value: 11 }),
              field("dppDenominator", "Penyebut DPP", { kind: "integer", value: 12 }),
              field("effectiveFrom", "Berlaku mulai", { kind: "date", required: true }),
              field("effectiveTo", "Berlaku sampai", { kind: "date" }),
              field("legalBasis", "Dasar hukum"),
              field("verified", "Sudah diverifikasi", { kind: "check" }),
            ],
          }),
        },
      ] : [],
    }} />
    {showCalc && <Dialog title="Simulasi pajak" onClose={() => setShowCalc(false)}>
      <form onSubmit={runCalc} className="form-fields">
        <label className="form-field" onFocus={() => setCodesRevision((current) => current + 1)}><span>Kode pajak *</span>
          <Select name="taxCode" required defaultValue="">
            <option value="">Pilih kode pajak</option>
            {taxCodes.filter((row) => row.active !== false).map((row) => <option key={str(row, "code")} value={str(row, "code")}>{`${displayCode(str(row, "code"))} — ${str(row, "name")}`}</option>)}
          </Select></label>
        <label className="form-field"><span>Tanggal acuan *</span><DateInput name="referenceDate" required /></label>
        <label className="form-field"><span>Nilai dasar *</span><DecimalInput label="Nilai dasar" value={calcAmount} onChange={setCalcAmount} /></label>
        <label className="form-field"><span>Termasuk harga</span><input name="priceInclusive" type="checkbox" /></label>
        <div className="wide inline-actions" style={{ justifyContent: "flex-end" }}>
          <button type="submit" className="button primary">Hitung pajak</button>
        </div>
      </form>
      {calcError && <p className="form-message" style={{ margin: "0 16px 16px" }} role="alert">{calcError}</p>}
      {calcResult && (
        <dl className="detail-grid" style={{ borderTop: "1px solid var(--border)" }}>
          <div><dt>Tarif / DPP</dt><dd>{String(calcResult.ratePercent ?? "")}% · {String(calcResult.dppNumerator ?? "")}/{String(calcResult.dppDenominator ?? "")}</dd></div>
          <div><dt>Dasar hukum</dt><dd>{String(calcResult.legalBasis ?? "—")} {calcResult.verified === false ? "(belum diverifikasi)" : ""}</dd></div>
          <div><dt>DPP</dt><dd className="numeric">{formatDecimal(String(calcResult.dppAmount ?? "0.00"))}</dd></div>
          <div><dt>Pajak</dt><dd className="numeric">{formatDecimal(String(calcResult.taxAmount ?? "0.00"))}</dd></div>
          <div><dt>Total</dt><dd className="numeric"><strong>{formatDecimal(String(calcResult.totalAmount ?? "0.00"))}</strong></dd></div>
        </dl>
      )}
    </Dialog>}
  </>;
}

export function PaymentTermsScreen() {
  const user = useSession();
  const canEdit = has(user, ["contacts:create", "accounting:create"]);
  const screen = findScreen("/contacts/payment-terms");
  return <ResourceList screen={screen} config={{
    endpoint: "/payment-terms", item: "Termin pembayaran",
    columns: [
      ...pairs({ code: "Kode", name: "Nama" }),
      { key: "lines", label: "Jadwal", render: (r: Row) => ((r.lines ?? []) as { portionPercent: string; days: number; base: string }[])
        .map((line) => `${formatQty(line.portionPercent).replace(/,0+$/, "")}% · ${line.days} hari setelah ${dueBases[line.base] ?? "tanggal faktur"}`).join("; ") || "—" },
    ],
    filters: [q("Cari kode atau nama")],
    create: canEdit ? () => ({
      title: "Tambah termin pembayaran", path: "/payment-terms",
      fields: [
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("days", "Jumlah hari (100%)", { kind: "integer", required: true, value: 30 }),
        field("base", "Dasar jatuh tempo", {
          kind: "select", required: true, value: "invoice_date",
          options: [{ value: "invoice_date", label: "Tanggal faktur" }, { value: "end_of_month", label: "Akhir bulan" }],
        }),
      ],
      mapValues: (values) => ({
        code: values.code,
        name: values.name,
        lines: [{ portionPercent: "100.00", days: values.days, base: values.base }],
      }),
    }) : undefined,
  }} />;
}

export function WarehousesScreen() {
  const user = useSession();
  const canEdit = has(user, ["inventory:create", "branches:create"]);
  const screen = findScreen("/inventory/warehouses");
  const types = { regular: "Biasa", transit: "Transit", quarantine: "Karantina" };
  return <ResourceList screen={screen} config={{
    endpoint: "/warehouses", item: "Gudang", exportEntity: "warehouses",
    renderRows: (rows, open) => <WarehouseTree rows={rows} onOpen={open} />,
    columns: [
      ...pairs({ code: "Kode", name: "Nama", branchName: "Cabang" }),
      { key: "type", label: "Tipe", render: (r: Row) => types[str(r, "type") as keyof typeof types] ?? str(r, "type") },
      statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
    ],
    filters: [
      q("Cari kode atau nama"),
      { key: "branchId", label: "Semua cabang", options: options(user.branches) },
      { key: "type", label: "Semua tipe", options: choices(types) },
    ],
    create: canEdit ? () => ({
      title: "Tambah gudang", path: "/warehouses",
      fields: [
        field("branchId", "Cabang", { kind: "select", required: true, options: options(user.branches) }),
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("type", "Tipe gudang", { kind: "select", required: true, options: choices(types), value: "regular" }),
        field("active", "Aktif", { kind: "check", value: true }),
      ],
    }) : undefined,
    actions: (row) => canEdit ? [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah gudang", path: idPath("/warehouses", row), method: "PUT",
        fields: withValues([
          field("name", "Nama", { required: true }),
          field("active", "Aktif", { kind: "check" }),
        ], row),
      }),
    }] : [],
  }} />;
}

export function UomsScreen() {
  const user = useSession();
  const canEdit = has(user, "items:create");
  const screen = findScreen("/inventory/units");
  return <ResourceList screen={screen} config={{
    endpoint: "/uoms", item: "Satuan",
    columns: [
      ...pairs({ code: "Kode", name: "Nama" }),
      { key: "isIntegerOnly", label: "Bilangan bulat", render: (r: Row) => r.isIntegerOnly ? "Ya" : "Tidak" },
      statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
    ],
    filters: [q("Cari kode atau nama")],
    create: canEdit ? () => ({
      title: "Tambah satuan", path: "/uoms",
      fields: [
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("isIntegerOnly", "Hanya bilangan bulat (wajib untuk barang berseri)", { kind: "check" }),
        field("active", "Aktif", { kind: "check", value: true }),
      ],
    }) : undefined,
    actions: (row) => canEdit ? [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah satuan", path: idPath("/uoms", row), method: "PUT",
        fields: withValues([
          field("name", "Nama", { required: true }),
          field("isIntegerOnly", "Hanya bilangan bulat", { kind: "check" }),
          field("active", "Aktif", { kind: "check" }),
        ], row),
      }),
    }] : [],
  }} />;
}

export function ItemCategoriesScreen() {
  const user = useSession();
  const canEdit = has(user, "items:create");
  const screen = findScreen("/inventory/categories");
  return <ResourceList screen={screen} config={{
    endpoint: "/item-categories", item: "Kategori barang",
    columns: [...pairs({ code: "Kode", name: "Nama" }), statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"])],
    filters: [q("Cari kode atau nama")],
    create: canEdit ? () => ({
      title: "Tambah kategori barang", path: "/item-categories",
      fields: [
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("active", "Aktif", { kind: "check", value: true }),
      ],
    }) : undefined,
    actions: (row) => canEdit ? [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah kategori barang", path: idPath("/item-categories", row), method: "PUT",
        fields: withValues([field("name", "Nama", { required: true }), field("active", "Aktif", { kind: "check" })], row),
      }),
    }] : [],
  }} />;
}

export function ItemsScreen() {
  const user = useSession();
  const canEdit = has(user, "items:create");
  const screen = findScreen("/inventory/items");
  const itemTypes = { stock: "Stok", service: "Jasa" };
  const customColumns = useCustomColumns("item");
  const hasCustomItem = useHasCustomFields("item");
  return <ResourceList screen={screen} config={{
    endpoint: "/items", item: "Barang", paged: true, exportEntity: "items", importKind: "items",
    detailHref: (row) => `/inventory/items/${row.id}`,
    columns: [
      ...pairs({ sku: "SKU", name: "Nama" }),
      { key: "itemType", label: "Tipe", render: (r: Row) => itemTypes[str(r, "itemType") as keyof typeof itemTypes] ?? str(r, "itemType") },
      { key: "tracking", label: "Pelacakan", render: (r: Row) => [r.hasBatch ? "Batch" : "", r.hasSerial ? "Seri" : "", r.hasExpiry ? "ED" : ""].filter(Boolean).join(", ") || "—" },
      statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
      ...customColumns,
    ],
    filters: [
      q("Cari SKU atau nama"),
      { key: "itemType", label: "Semua tipe", options: choices(itemTypes) },
      { key: "active", label: "Semua status", options: choices(activeStatuses) },
    ],
    create: canEdit ? async () => {
      const [uomsRes, catRes] = await Promise.all([
        api<{ data: Named[] | null }>("/uoms"),
        api<{ data: Named[] | null }>("/item-categories"),
      ]);
      const uomOptions = options(uomsRes.data ?? []);
      const catOptions = options(catRes.data ?? []);
      return {
        title: "Tambah barang / jasa", path: "/items", dialogSize: "default" as const, fullHref: "/inventory/items/new",
        fields: [
          field("sku", "SKU", { required: true }),
          field("name", "Nama", { required: true }),
          field("itemType", "Tipe", { kind: "select", required: true, options: choices(itemTypes), value: "stock" }),
          field("categoryId", "Kategori", { kind: "select", options: catOptions }),
          field("baseUomId", "Satuan dasar", { kind: "select", required: true, options: uomOptions }),
          field("hasBatch", "Lacak batch", { kind: "check" }),
          field("hasExpiry", "Lacak kedaluwarsa (wajib batch)", { kind: "check" }),
          field("hasSerial", "Lacak nomor seri (satuan bulat)", { kind: "check" }),
          field("active", "Aktif", { kind: "check", value: true }),
          ...(hasCustomItem ? [field("custom", "Isian tambahan", { render: () => <CustomFieldsInput entity="item" /> })] : []),
        ],
        mapValues: withCustomValues,
      };
    } : undefined,
  }} />;
}

export function PartyGroupsScreen() {
  const user = useSession();
  const canEdit = has(user, "contacts:create");
  const screen = findScreen("/contacts/groups");
  const kinds = { customer: "Pelanggan", supplier: "Pemasok", both: "Keduanya" };
  return <ResourceList screen={screen} config={{
    endpoint: "/party-groups", item: "Grup kontak",
    columns: [
      ...pairs({ code: "Kode", name: "Nama" }),
      { key: "kind", label: "Jenis", render: (r: Row) => kinds[str(r, "kind") as keyof typeof kinds] ?? "—" },
      { key: "defaultCreditLimit", label: "Limit kredit bawaan", numeric: true, render: (r: Row) => str(r, "defaultCreditLimit") ? formatDecimal(str(r, "defaultCreditLimit")) : "—" },
    ],
    filters: [q("Cari kode atau nama"), { key: "kind", label: "Semua jenis", options: choices(kinds) }],
    create: canEdit ? () => ({
      title: "Tambah grup kontak", path: "/party-groups",
      fields: [
        field("kind", "Jenis", { kind: "select", required: true, options: choices(kinds) }),
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("defaultCreditLimit", "Limit kredit bawaan", { kind: "decimal" }),
      ],
    }) : undefined,
  }} />;
}

export function TerritoriesScreen() {
  const user = useSession();
  const canEdit = has(user, "contacts:create");
  const screen = findScreen("/contacts/territories");
  return <ResourceList screen={screen} config={{
    endpoint: "/territories", item: "Wilayah",
    columns: [...pairs({ code: "Kode", name: "Nama" }), statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"])],
    filters: [q("Cari kode atau nama")],
    create: canEdit ? () => ({
      title: "Tambah wilayah", path: "/territories",
      fields: [
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("active", "Aktif", { kind: "check", value: true }),
      ],
    }) : undefined,
  }} />;
}

export function PartiesScreen() {
  const user = useSession();
  const canEdit = has(user, "contacts:create");
  const screen = findScreen("/contacts/list");
  const kinds = { customer: "Pelanggan", supplier: "Pemasok" };
  const customColumns = useCustomColumns("party");
  const hasCustomParty = useHasCustomFields("party");
  async function contactFields(row?: Row) {
    const owners = has(user, "admin_settings:view") ? "/users?active=true" : has(user, "sales_orders:view") ? "/salespeople" : null;
    const [groups, territories, terms, people] = await Promise.all([
      apiAll<Named>("/party-groups").then((result) => result.data),
      apiAll<Named>("/territories").then((result) => result.data),
      apiAll<Named>("/payment-terms").then((result) => result.data),
      owners ? apiAll<Named & { active?: boolean }>(owners).then((result) => result.data.filter((person) => person.active !== false)) : [],
    ]);
    return withValues([
      field("name", "Nama", { required: true }),
      field("isCustomer", "Pelanggan", { kind: "check", value: true }),
      field("isSupplier", "Pemasok", { kind: "check" }),
      field("npwp", "NPWP"), field("nik", "NIK"), field("nitku", "NITKU"), field("taxCategory", "Kategori pajak"),
      field("creditLimit", "Limit kredit", { kind: "decimal", value: row ? "" : "0.00" }),
      field("groupId", "Grup kontak", { kind: "select", options: options(groups) }),
      field("territoryId", "Wilayah", { kind: "select", options: options(territories) }),
      field("paymentTermId", "Termin pembayaran", { kind: "select", options: options(terms) }),
      ...(owners ? [field("ownerId", "Penanggung jawab sales", { kind: "select", options: options(people) })] : []),
      ...(row ? [field("active", "Aktif", { kind: "check" })] : [field("branchId", "Cabang", { kind: "select", options: options(user.branches) })]),
    ], row);
  }

  function contactValues(values: Record<string, unknown>) {
    const payload = withCustomValues(validateTaxIds(values));
    for (const key of ["addresses", "contacts"]) {
      if (typeof payload[key] === "string") payload[key] = JSON.parse(payload[key]);
    }
    if (!payload.isCustomer && !payload.isSupplier) throw new Error("Pilih pelanggan, pemasok, atau keduanya.");
    return payload;
  }
  return <ResourceList screen={screen} config={{
    endpoint: "/parties", item: "Kontak", paged: true, exportEntity: "parties", importKind: "parties",
    detailEndpoint: (row) => idPath("/parties", row),
    columns: [
      ...pairs({ code: "Kode", name: "Nama", npwp: "NPWP" }),
      { key: "role", label: "Jenis", render: (r: Row) => [r.isCustomer ? "Pelanggan" : "", r.isSupplier ? "Pemasok" : ""].filter(Boolean).join(", ") || "—" },
      statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
      ...customColumns,
    ],
    details: [
      ...pairs({ code: "Kode", name: "Nama", npwp: "NPWP", nik: "NIK", nitku: "NITKU", taxCategory: "Kategori pajak" }),
      { key: "creditLimit", label: "Limit kredit", render: (r: Row) => str(r, "creditLimit") ? formatDecimal(str(r, "creditLimit")) : "—" },
    ],
    detailContent: (row) => <PartyDetails key={row.id} party={row} canCreate={canEdit} canUpdate={has(user, "contacts:update")} />,
    filters: [
      q("Cari kode atau nama"),
      { key: "kind", label: "Semua jenis", options: choices(kinds) },
      { key: "active", label: "Semua status", options: choices(activeStatuses) },
    ],
    create: canEdit ? async (full) => ({
      title: "Tambah kontak", path: "/parties", dialogSize: "default",
      fields: [
        field("code", "Kode", { required: true }),
        ...(full ? await contactFields() : [
          field("name", "Nama", { required: true }),
          field("isCustomer", "Pelanggan", { kind: "check", value: true }),
          field("isSupplier", "Pemasok", { kind: "check" }),
          field("branchId", "Cabang", { kind: "select", options: options(user.branches) }),
        ]),
        field("addresses", "Alamat", { section: "Alamat dan narahubung", render: () => <PartyPeople quick={!full} /> }),
        field("contacts", "Narahubung", { section: "Alamat dan narahubung", render: () => null }),
        ...(full && hasCustomParty ? [field("custom", "Isian tambahan", { section: "Tambahan", render: () => <CustomFieldsInput entity="party" /> })] : []),
      ],
      mapValues: contactValues,
    }) : undefined,
    actions: (row) => canEdit ? [
      {
        label: "Ubah",
        edit: async () => ({
          title: "Ubah kontak", path: idPath("/parties", row), method: "PUT",
          fields: [...await contactFields(row), ...(hasCustomParty ? [field("custom", "Isian tambahan", { render: () => <CustomFieldsInput entity="party" id={row.id} /> })] : [])],
          mapValues: contactValues,
        }),
      },
      ...(row.isCustomer ? [
        {
          label: "Pengaturan pelanggan",
          edit: async () => {
            const current = await api<{ data: Record<string, unknown> }>(`${idPath("/parties", row)}/customer-setting`)
              .then((r) => r.data ?? {})
              .catch(() => ({} as Record<string, unknown>));
            return {
              title: `Pengaturan pelanggan — ${str(row, "name")}`,
              path: `${idPath("/parties", row)}/customer-setting`,
              method: "PUT" as const,
              description: "Atur wajib SO/surat jalan, limit kredit, sisa umur minimum, dan pembekuan pelanggan.",
              fields: [
                field("requireSo", "Wajib SO sebelum faktur", { kind: "check", value: current.requireSo !== false }),
                field("requireDelivery", "Wajib surat jalan sebelum faktur", { kind: "check", value: current.requireDelivery !== false }),
                field("creditLimitOverride", "Override limit kredit (Rp)", { kind: "decimal", value: String(current.creditLimitOverride ?? "") }),
                field("overdueDaysBlock", "Blokir tunggakan (hari)", { kind: "integer", min: 0, value: String(current.overdueDaysBlock ?? "") }),
                field("minShelfLifeDays", "Sisa umur minimum (hari)", { kind: "integer", min: 0, value: String(current.minShelfLifeDays ?? "") }),
                field("frozen", "Bekukan pelanggan", { kind: "check", value: Boolean(current.frozen) }),
                field("frozenReason", "Alasan pembekuan", { kind: "textarea", value: String(current.frozenReason ?? "") }),
              ],
            };
          },
        },
      ] : []),
      ...(row.isSupplier ? [
        {
          label: "Pengaturan pemasok",
          edit: async () => {
            const current = await api<{ data: Record<string, unknown> }>(`${idPath("/parties", row)}/supplier-setting`)
              .then((r) => r.data ?? {})
              .catch(() => ({} as Record<string, unknown>));
            return {
              title: `Pengaturan pemasok — ${str(row, "name")}`,
              path: `${idPath("/parties", row)}/supplier-setting`,
              method: "PUT" as const,
              description: "Atur wajib PO/penerimaan, toleransi selisih, dan blokir transaksi pemasok.",
              fields: [
                field("requirePo", "Wajib PO sebelum tagihan barang", { kind: "check", value: current.requirePo !== false }),
                field("requireReceipt", "Wajib penerimaan sebelum tagihan barang", { kind: "check", value: current.requireReceipt !== false }),
                field("matchTolerance", "Toleransi selisih (Rp)", { kind: "decimal", value: String(current.matchTolerance ?? "0.00") }),
                field("blockType", "Blokir pemasok", {
                  kind: "select",
                  value: String(current.blockType ?? "none"),
                  options: [
                    { value: "none", label: "Tidak diblokir" },
                    { value: "bills", label: "Blokir tagihan" },
                    { value: "payments", label: "Blokir pembayaran" },
                    { value: "all", label: "Blokir semua" },
                  ],
                }),
                field("blockReason", "Alasan blokir", { kind: "textarea", value: String(current.blockReason ?? "") }),
                field("blockUntil", "Blokir sampai tanggal (opsional)", { kind: "date", value: String(current.blockUntil ?? "") }),
              ],
            };
          },
        },
      ] : []),
    ] : [],
  }} />;
}
