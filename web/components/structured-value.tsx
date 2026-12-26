import { formatDecimal } from "@/lib/decimal";

const labels: Record<string, string> = {
  active: "Aktif", address: "Alamat", amount: "Jumlah", baseCurrency: "Mata uang dasar",
  branchIds: "Cabang", cancelReason: "Alasan pembatalan", code: "Kode",
  count: "Jumlah", docDate: "Tanggal dokumen", docSeries: "Seri dokumen",
  docType: "Jenis dokumen", effectiveFrom: "Berlaku sejak", effectiveTo: "Berlaku hingga",
  email: "Email", format: "Format", isPkp: "PKP", legalName: "Nama badan usaha",
  letterhead: "Kop surat", logoUrl: "URL logo", name: "Nama", notes: "Catatan",
  number: "Nomor dokumen", period: "Periode", phone: "Telepon", postingDate: "Tanggal posting",
  prefix: "Awalan", reason: "Alasan", roleIds: "Peran", status: "Status",
  totalAmount: "Total", taxRegime: "Rezim PPh", verified: "Terverifikasi", version: "Versi",
};
const status: Record<string, string> = {
  draft: "Draft", pending_approval: "Menunggu persetujuan", approved: "Disetujui",
  posted: "Diposting", cancelled: "Dibatalkan", open: "Terbuka", locked: "Terkunci",
  queued: "Dalam antrean", running: "Berjalan", completed: "Selesai", failed: "Gagal",
};

function labelOf(key: string) {
  if (Object.hasOwn(labels, key)) return labels[key];
  const words = key.replace(/([a-z0-9])([A-Z])/g, "$1 $2").replace(/[_-]+/g, " ");
  return words.charAt(0).toLocaleUpperCase("id") + words.slice(1);
}

export function StructuredValue({ value }: { value: unknown }) {
  if (value == null || value === "") return "—";
  if (typeof value === "boolean") return value ? "Ya" : "Tidak";
  if (typeof value === "number" || typeof value === "string") return String(value);
  if (Array.isArray(value)) {
    if (!value.length) return "—";
    return <ul className="structured-list">{value.map((item, index) =>
      <li key={index}><StructuredValue value={item} /></li>
    )}</ul>;
  }
  if (typeof value !== "object") return "—";
  const entries = Object.entries(value);
  if (!entries.length) return "—";
  return <dl className="structured-value">{entries.map(([key, item]) => <div key={key}>
    <dt>{labelOf(key)}</dt>
    <dd className={key === "totalAmount" || key === "amount" ? "numeric" : undefined}>
      <StructuredValue value={
        typeof item !== "string" ? item :
          key === "status" && Object.hasOwn(status, item) ? status[item] :
          key === "totalAmount" || key === "amount" ? formatDecimal(item) : item
      } />
    </dd>
  </div>)}</dl>;
}
