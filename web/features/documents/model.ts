import { dateColumn, documentStatuses, statusColumn } from "@/lib/screen-fields";

export type LedgerEvent = {
  id: string;
  postingDate: string;
  purpose: string;
  debit: string;
  credit: string;
};

export type FoundationDocument = {
  id: string;
  docType: string;
  number: string | null;
  branchId: string;
  docDate: string;
  postingDate: string;
  status: keyof typeof documentStatuses;
  version: number;
  currency: string;
  totalAmount: string;
  notes: string | null;
  cancelReason: string | null;
  amendedFromId: string | null;
  createdBy: string;
  createdAt?: string;
  updatedAt?: string;
  approvedAt?: string | null;
  approvedBy?: string | null;
  postedAt?: string | null;
  postedBy?: string | null;
  cancelledAt?: string | null;
  cancelledBy?: string | null;
  ledgerEvents?: LedgerEvent[];
};

export function documentHref(id: string) {
  return `/documents/${encodeURIComponent(id)}`;
}

export function documentApiPath(id: string) {
  return `/documents/${encodeURIComponent(id)}`;
}

export const documentStatus = statusColumn(
  "status", "Status", documentStatuses, ["posted", "approved"], ["cancelled"], ["pending_approval"],
);

export function documentTitle(doc: FoundationDocument) {
  return doc.number || "Draft tanpa nomor";
}

const date = dateColumn("date", "Tanggal");
const timestamp = dateColumn("date", "Waktu (WIB)", true);

export function displayDate(value: string, withTime = false) {
  return value ? (withTime ? timestamp : date).render?.({ id: "", date: value }) : "—";
}
