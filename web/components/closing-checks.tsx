import { showDate } from "@/lib/business-date";
import { formatDecimal } from "@/lib/decimal";
import { DataTable, Status } from "./table";

export type ClosingCheck = {
  code: string;
  label: string;
  passed: boolean;
  details?: string;
  pendingCount?: number;
  pendingDocs?: { docType: string; docNumber: string; docDate: string; status: string }[];
};

const docTypes: Record<string, string> = {
  expense_claim: "Klaim beban", vendor_bill: "Tagihan pemasok", sales_invoice: "Faktur penjualan",
  payment: "Pembayaran", pos_sale: "Transaksi POS",
};
const databaseID = /[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;

const statuses: Record<string, string> = {
  draft: "Draf", pending_approval: "Menunggu persetujuan", approved: "Disetujui",
  posted: "Terposting", cancelled: "Dibatalkan", open: "Terbuka",
};

function formatCheckDetails(details: string): string {
  return details
    .replace(/\bopening_clearing\b/g, "kliring saldo awal")
    .replace(/\bdraft\b/g, "draf")
    .replace(/-?\d+\.\d{2,}/g, (value) => formatDecimal(value));
}

export function ClosingChecks({ checks }: { checks: ClosingCheck[] }) {
  return <div className="wide">
    {checks.map((check) => <section key={check.code} className="document-section">
      <Status tone={check.passed ? "good" : "bad"}>{check.passed ? "Lulus" : "Periksa"}</Status>{" "}{check.label}
      {check.details && <p>{formatCheckDetails(check.details)}</p>}
      {check.pendingCount !== undefined && check.pendingCount > 0 && <p>{check.pendingCount} dokumen tertunda{check.pendingDocs && check.pendingCount > check.pendingDocs.length ? ` · ${check.pendingDocs.length} ditampilkan` : ""}</p>}
      {!!check.pendingDocs?.length && <DataTable title={`Dokumen tertunda — ${check.label}`}
        rows={check.pendingDocs.map((doc, index) => ({ ...doc, id: String(index) }))}
        columns={[
          { key: "docType", label: "Jenis dokumen", render: (doc) => docTypes[doc.docType] ?? "Dokumen" },
          { key: "docNumber", label: "Nomor", render: (doc) => doc.docNumber && !databaseID.test(doc.docNumber) ? doc.docNumber : doc.status === "cancelled" ? "—" : doc.status === "draft" ? "Draf" : "Belum bernomor" },
          { key: "docDate", label: "Tanggal", render: (doc) => showDate(doc.docDate) },
          { key: "status", label: "Status", render: (doc) => statuses[doc.status] ?? doc.status },
        ]} />}
    </section>)}
  </div>;
}

export function closingErrorDetails(details: unknown) {
  const report = details as { checks?: ClosingCheck[]; items?: ClosingCheck[]; periodName?: string; periodCode?: string } | null;
  const checks = report?.checks ?? report?.items;
  const period = report?.periodName || report?.periodCode;
  if (!Array.isArray(checks) || !checks.length) return null;
  return <div className="wide">
    {period && <strong>{period}</strong>}
    <ClosingChecks checks={checks} />
  </div>;
}
