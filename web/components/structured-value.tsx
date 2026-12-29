import { displayDateValue, showDate } from "@/lib/business-date";
import { displayCode } from "@/lib/display-labels";
import { formatDecimal } from "@/lib/decimal";

const labels: Record<string, string> = {
  key: "Kunci", type: "Jenis", createdAt: "Dibuat pada", updatedAt: "Diperbarui pada",
  dbRate: "Tarif saldo menurun", slRate: "Tarif garis lurus", years: "Tahun", assets: "Aset",
  active: "Aktif", address: "Alamat", amount: "Jumlah", baseCurrency: "Mata uang dasar",
  branchIds: "Cabang", cancelReason: "Alasan pembatalan", code: "Kode",
  count: "Jumlah", docDate: "Tanggal dokumen", docSeries: "Seri dokumen",
  docType: "Jenis dokumen", effectiveFrom: "Berlaku sejak", effectiveTo: "Berlaku hingga",
  email: "Email", format: "Format", isPkp: "PKP", legalName: "Nama badan usaha",
  letterhead: "Kop surat", logoUrl: "URL logo", name: "Nama", notes: "Catatan",
  number: "Nomor dokumen", period: "Periode", phone: "Telepon", postingDate: "Tanggal posting",
  prefix: "Awalan", reason: "Alasan", roleIds: "Peran", status: "Status",
  totalAmount: "Total", taxRegime: "Rezim PPh", verified: "Terverifikasi", version: "Versi",
  ratePercent: "Tarif (%)", effectiveDate: "Berlaku sejak", dutyAmount: "Bea meterai",
  decimals: "Jumlah desimal", decimalSeparator: "Pemisah desimal", thousandsSeparator: "Pemisah ribuan",
  receiptWidth: "Lebar struk", edcMdrPercent: "MDR EDC (%)", nonDepreciable: "Tidak disusutkan",
};
const status: Record<string, string> = {
  draft: "Draf", pending_approval: "Menunggu persetujuan", approved: "Disetujui",
  posted: "Diposting", cancelled: "Dibatalkan", open: "Terbuka", locked: "Terkunci", active: "Aktif", inactive: "Nonaktif",
  queued: "Dalam antrean", running: "Berjalan", completed: "Selesai", failed: "Gagal",
};

function labelOf(key: string) {
  if (Object.hasOwn(labels, key)) return labels[key];
  if (key.includes(" ")) return key; // sudah berupa label
  const words = key.replace(/([a-z0-9])([A-Z])/g, "$1 $2").replace(/[_-]+/g, " ");
  return words.charAt(0).toLocaleUpperCase("id") + words.slice(1);
}

export function StructuredValue({ value }: { value: unknown }) {
  if (value == null || value === "") return "—";
  if (typeof value === "boolean") return value ? "Ya" : "Tidak";
  if (typeof value === "number" || typeof value === "string") return displayDateValue(displayCode(String(value)));
  if (Array.isArray(value)) {
    if (!value.length) return "—";
    return <ul className="structured-list">{value.map((item, index) =>
      <li key={index}><StructuredValue value={item} /></li>
    )}</ul>;
  }
  if (typeof value !== "object") return "—";
  // ID database tidak pernah ditampilkan.
  const entries = Object.entries(value).filter(([key, item]) => !/(^id|Id|Ids|By)$/.test(key) && !(typeof item === "string" && /^[a-z]{2,6}-[0-9a-f]{8}-[0-9a-f]{4}-/.test(item)));
  if (!entries.length) return "—";
  return <dl className="structured-value">{entries.map(([key, item]) => <div key={key}>
    <dt>{labelOf(key)}</dt>
    <dd className={key === "totalAmount" || key === "amount" ? "numeric" : undefined}>
      <StructuredValue value={
        typeof item !== "string" ? item :
          key === "status" && Object.hasOwn(status, item) ? status[item] :
          /At$/.test(key) && /^\d{4}-\d{2}-\d{2}T/.test(item) ? showDate(item, true) :
          /Date$/.test(key) && /^\d{4}-\d{2}-\d{2}$/.test(item) ? showDate(item) :
          key === "totalAmount" || key === "amount" ? formatDecimal(item) : item
      } />
    </dd>
  </div>)}</dl>;
}
