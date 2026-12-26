"use client";

import { useState, type FormEvent } from "react";
import { Calculator, Download } from "lucide-react";
import { api, has, type Named } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { choices, field, idPath, options, pairs, q, reason, statusColumn, withValues } from "@/lib/screen-fields";
import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { PageHeader } from "@/components/page-header";
import { Status } from "@/components/table";
import { DateInput } from "@/components/date-input";

function findScreen(path: string) {
  return screens.find((item) => item.path === path)!;
}

const activeStatuses = { true: "Aktif", false: "Nonaktif" };

export function FiscalYearsScreen() {
  const user = useSession();
  const canEdit = has(user, "accounting:create");
  const screen = findScreen("/keuangan/tahun-buku");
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

export function AccountsScreen() {
  const user = useSession();
  const canEdit = has(user, "accounting:create");
  const screen = findScreen("/keuangan/akun");
  const rootTypes = { asset: "Aset", liability: "Kewajiban", equity: "Ekuitas", income: "Pendapatan", expense: "Beban" };
  const accountTypes: Record<string, string> = { cash: "Kas", bank: "Bank", receivable: "Piutang", payable: "Utang", advance_supplier: "Uang muka pemasok", advance_customer: "Uang muka pelanggan", stock: "Persediaan", stock_transit: "Persediaan transit", grni: "Diterima belum ditagih", tax_input: "Pajak masukan", tax_output: "Pajak keluaran", tax_prepaid: "Pajak dibayar dimuka", tax_payable: "Utang pajak", fixed_asset: "Aset tetap", accumulated_depreciation: "Akumulasi penyusutan", interbranch: "Antar cabang", equity: "Ekuitas", retained_earnings: "Laba ditahan", opening_clearing: "Kliring saldo awal", income: "Pendapatan", expense: "Beban", cogs: "Harga pokok", other: "Lainnya" };
  const columns = [
    ...pairs({ code: "Kode", name: "Nama" }),
      { key: "rootType", label: "Kelompok", render: (row: Record<string, unknown>) => rootTypes[row.rootType as keyof typeof rootTypes] ?? String(row.rootType) },
      { key: "accountType", label: "Tipe", render: (row: Record<string, unknown>) => accountTypes[String(row.accountType)] ?? String(row.accountType) },
      ...pairs({ currency: "Mata uang" }),
    { key: "isGroup", label: "Grup", render: (row: Row) => row.isGroup ? "Grup" : "Akun" },
    statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
  ];
  return <ResourceList screen={screen} config={{
    endpoint: "/accounts", item: "Akun",
    columns,
    filters: [
      q("Cari kode atau nama"),
      { key: "rootType", label: "Semua kelompok", options: choices(rootTypes) },
      { key: "active", label: "Semua status", options: choices(activeStatuses) },
    ],
    create: canEdit ? async () => {
      const { data } = await api<{ data: Row[] | null }>("/accounts?isGroup=true");
      const groupOptions = (data ?? []).map((item) => ({ value: item.id, label: `${str(item, "code")} — ${str(item, "name")}` }));
      return {
        title: "Tambah akun", path: "/accounts",
        fields: [
          field("code", "Kode", { required: true }),
          field("name", "Nama", { required: true }),
          field("parentId", "Induk (grup)", { kind: "select", options: groupOptions }),
          field("rootType", "Kelompok", { kind: "select", required: true, options: choices(rootTypes) }),
          field("accountType", "Tipe akun", { hint: "Contoh: cash, bank, receivable, payable, stock, income, expense" }),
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
  const screen = findScreen("/keuangan/dimensi");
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
  const screen = findScreen("/keuangan/pemetaan-akun");
  const scopeTypes = { transaction: "Transaksi", item_category: "Kategori barang", party: "Kontak" };
  return <ResourceList screen={screen} config={{
    endpoint: "/account-mappings", item: "Pemetaan akun",
    columns: pairs({ scopeType: "Lingkup", scopeKey: "Kunci lingkup", mappingKey: "Peran akun", accountCode: "Kode akun", accountName: "Nama akun" }),
    filters: [{ key: "scopeType", label: "Semua lingkup", options: choices(scopeTypes) }],
    create: canEdit ? async () => {
      const { data } = await api<{ data: Row[] | null }>("/accounts?isGroup=false&active=true");
      const accountOptions = (data ?? []).map((item) => ({ value: item.id, label: `${str(item, "code")} — ${str(item, "name")}` }));
      return {
        title: "Atur pemetaan akun", path: "/account-mappings", method: "PUT",
        fields: [
          field("scopeType", "Lingkup", { kind: "select", required: true, options: choices(scopeTypes) }),
          field("scopeKey", "Kunci lingkup", { required: true, hint: "Contoh: inventory, sales, purchase" }),
          field("mappingKey", "Peran akun", { required: true, hint: "Contoh: stock_account, stock_adjustment, opening_clearing" }),
          field("accountId", "Akun", { kind: "select", required: true, options: accountOptions }),
          reason(),
        ],
      };
    } : undefined,
  }} />;
}

export function TaxCodesScreen() {
  const user = useSession();
  const canEdit = has(user, ["tax:create", "accounting:create"]);
  const screen = findScreen("/pajak/kode");
  const [calcResult, setCalcResult] = useState<Record<string, unknown> | null>(null);
  const [calcError, setCalcError] = useState("");
  const treatments = { taxable: "Kena pajak", zero_rated: "Tarif 0%", exempt: "Dibebaskan", non_object: "Bukan objek" };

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
          amount: String(fd.get("amount") ?? "").trim(),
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
      columns: [
        ...pairs({ code: "Kode", name: "Nama", taxKind: "Jenis" }),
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
    <section className="panel" style={{ maxWidth: 880 }} aria-label="Simulasi mesin pajak bertanggal">
      <div className="form-header"><h2><Calculator style={{ verticalAlign: "middle" }} /> Simulasi mesin pajak bertanggal (TAX-01)</h2></div>
      <form onSubmit={runCalc} className="form-fields">
        <label className="form-field"><span>Kode pajak *</span><input name="taxCode" required placeholder="PPN_UMUM" /></label>
        <label className="form-field"><span>Tanggal acuan *</span><DateInput name="referenceDate" required /></label>
        <label className="form-field"><span>Nilai dasar (format API, mis. 1000000.00) *</span><input name="amount" required placeholder="1000000.00" /></label>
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
    </section>
  </>;
}

export function PaymentTermsScreen() {
  const user = useSession();
  const canEdit = has(user, ["contacts:create", "accounting:create"]);
  const screen = findScreen("/kontak/termin");
  return <ResourceList screen={screen} config={{
    endpoint: "/payment-terms", item: "Termin pembayaran",
    columns: pairs({ code: "Kode", name: "Nama", lines: "Jadwal" }),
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
  const screen = findScreen("/persediaan/gudang");
  const types = { regular: "Biasa", transit: "Transit", quarantine: "Karantina" };
  return <ResourceList screen={screen} config={{
    endpoint: "/warehouses", item: "Gudang",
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
  const screen = findScreen("/persediaan/satuan");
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
  const screen = findScreen("/persediaan/kategori");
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
  const screen = findScreen("/persediaan/barang");
  const itemTypes = { stock: "Stok", service: "Jasa" };
  return <ResourceList screen={screen} config={{
    endpoint: "/items", item: "Barang", paged: true,
    detailEndpoint: (row) => idPath("/items", row),
    columns: [
      ...pairs({ sku: "SKU", name: "Nama" }),
      { key: "itemType", label: "Tipe", render: (r: Row) => itemTypes[str(r, "itemType") as keyof typeof itemTypes] ?? str(r, "itemType") },
      { key: "tracking", label: "Pelacakan", render: (r: Row) => [r.hasBatch ? "Batch" : "", r.hasSerial ? "Seri" : "", r.hasExpiry ? "ED" : ""].filter(Boolean).join(", ") || "—" },
      statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
    ],
    details: [
      ...pairs({ sku: "SKU", name: "Nama", itemType: "Tipe", brand: "Merek", manufacturer: "Pabrikan", partNumber: "Part number", weight: "Berat", shelfLifeDays: "Umur simpan (hari)", leadTimeDays: "Lead time (hari)", warrantyDays: "Garansi (hari)", taxCategory: "Kategori pajak", uoms: "Konversi satuan", barcodes: "Barcode" }),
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
        title: "Tambah barang / jasa", path: "/items",
        fields: [
          field("sku", "SKU", { required: true }),
          field("name", "Nama", { required: true }),
          field("itemType", "Tipe", { kind: "select", required: true, options: choices(itemTypes), value: "stock" }),
          field("categoryId", "Kategori", { kind: "select", options: catOptions }),
          field("baseUomId", "Satuan dasar", { kind: "select", required: true, options: uomOptions }),
          field("purchaseUomId", "Satuan beli default", { kind: "select", options: uomOptions }),
          field("salesUomId", "Satuan jual default", { kind: "select", options: uomOptions }),
          field("hasBatch", "Lacak batch", { kind: "check" }),
          field("hasExpiry", "Lacak kedaluwarsa (wajib batch)", { kind: "check" }),
          field("hasSerial", "Lacak nomor seri (satuan bulat)", { kind: "check" }),
          field("brand", "Merek"),
          field("taxCategory", "Kategori pajak"),
          field("active", "Aktif", { kind: "check", value: true }),
        ],
      };
    } : undefined,
    actions: (row) => canEdit ? [
      {
        label: "Tambah barcode",
        edit: () => ({
          title: `Tambah barcode — ${str(row, "sku")}`,
          path: `${idPath("/items", row)}/barcodes`,
          fields: [field("code", "Kode barcode", { required: true })],
        }),
      },
      {
        label: "Ubah",
        edit: () => ({
          title: "Ubah barang", path: idPath("/items", row), method: "PUT",
          fields: withValues([
            field("name", "Nama", { required: true }),
            field("brand", "Merek"),
            field("active", "Aktif", { kind: "check" }),
          ], row),
        }),
      },
    ] : [],
  }} />;
}

export function PartyGroupsScreen() {
  const user = useSession();
  const canEdit = has(user, "contacts:create");
  const screen = findScreen("/kontak/grup");
  const kinds = { customer: "Pelanggan", supplier: "Pemasok" };
  return <ResourceList screen={screen} config={{
    endpoint: "/party-groups", item: "Grup kontak",
    columns: pairs({ code: "Kode", name: "Nama", kind: "Jenis", defaultCreditLimit: "Limit kredit bawaan" }),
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
  const screen = findScreen("/kontak/wilayah");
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
  const canExport = has(user, "contacts:export");
  const screen = findScreen("/kontak/daftar");
  const kinds = { customer: "Pelanggan", supplier: "Pemasok", both: "Keduanya" };
  return <ResourceList screen={screen} config={{
    endpoint: "/parties", item: "Kontak", paged: true,
    detailEndpoint: (row) => idPath("/parties", row),
    columns: [
      ...pairs({ code: "Kode", name: "Nama", npwp: "NPWP" }),
      { key: "role", label: "Jenis", render: (r: Row) => [r.isCustomer ? "Pelanggan" : "", r.isSupplier ? "Pemasok" : ""].filter(Boolean).join(", ") || "—" },
      statusColumn("active", "Status", activeStatuses, ["true"], [], ["false"]),
    ],
    details: pairs({ code: "Kode", name: "Nama", npwp: "NPWP", nik: "NIK", nitku: "NITKU", taxCategory: "Kategori pajak", creditLimit: "Limit kredit", addresses: "Alamat", contacts: "Narahubung" }),
    filters: [
      q("Cari kode atau nama"),
      { key: "kind", label: "Semua jenis", options: choices(kinds) },
      { key: "active", label: "Semua status", options: choices(activeStatuses) },
    ],
    headerAction: canExport ? (query) => (
      <a className="button outline" href={`/api/parties/export${query.size ? `?${query}` : ""}`} download>
        <Download /> Ekspor CSV
      </a>
    ) : undefined,
    create: canEdit ? () => ({
      title: "Tambah kontak", path: "/parties",
      fields: [
        field("code", "Kode", { required: true }),
        field("name", "Nama", { required: true }),
        field("isCustomer", "Pelanggan", { kind: "check", value: true }),
        field("isSupplier", "Pemasok", { kind: "check" }),
        field("npwp", "NPWP"),
        field("nik", "NIK"),
        field("nitku", "NITKU"),
        field("taxCategory", "Kategori pajak"),
        field("creditLimit", "Limit kredit", { kind: "decimal", value: "0.00" }),
      ],
    }) : undefined,
    actions: (row) => canEdit ? [
      {
        label: "Ubah",
        edit: () => ({
          title: "Ubah kontak", path: idPath("/parties", row), method: "PUT",
          fields: withValues([
            field("name", "Nama", { required: true }),
            field("npwp", "NPWP"),
            field("creditLimit", "Limit kredit", { kind: "decimal" }),
            field("active", "Aktif", { kind: "check" }),
          ], row),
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
              description: "Atur wajib SO/surat jalan, limit kredit, sisa umur minimum, dan pembekuan pelanggan (SAL-23, SAL-29, INV-26).",
              fields: [
                field("requireSo", "Wajib SO sebelum faktur", { kind: "check", value: current.requireSo !== false }),
                field("requireDelivery", "Wajib surat jalan sebelum faktur", { kind: "check", value: current.requireDelivery !== false }),
                field("creditLimitOverride", "Override limit kredit (Rp)", { kind: "decimal", value: String(current.creditLimitOverride ?? "0.00") }),
                field("overdueDaysBlock", "Blokir tunggakan (hari)", { value: String(current.overdueDaysBlock ?? 0) }),
                field("minShelfLifeDays", "Sisa umur minimum (hari)", { value: String(current.minShelfLifeDays ?? 0) }),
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
              description: "Atur wajib PO/penerimaan, toleransi selisih, dan blokir transaksi pemasok (PUR-16, PUR-18).",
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
        {
          label: "Tambah rekening bank",
          edit: () => ({
            title: `Rekening bank pemasok — ${str(row, "name")}`,
            path: `${idPath("/parties", row)}/bank-accounts`,
            method: "POST" as const,
            description: "Perubahan rekening bank pemasok dikirim ke inbox persetujuan dan baru berlaku setelah disetujui (MD-16, APR-08).",
            fields: [
              field("bankName", "Nama bank", { required: true }),
              field("accountNumber", "Nomor rekening", { required: true }),
              field("accountHolder", "Nama pemilik rekening", { required: true }),
              field("branchName", "Cabang bank"),
            ],
          }),
        },
      ] : []),
    ] : [],
  }} />;
}
