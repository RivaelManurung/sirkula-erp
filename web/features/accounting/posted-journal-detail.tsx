"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { DetailLayout, DetailSection } from "@/components/detail-layout";
import { PageHeader } from "@/components/page-header";
import { Status } from "@/components/table";
import { api } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { documentHref } from "@/lib/document-links";

type Journal = { id: string; number: string; branchId: string; postingDate: string; memo: string; sourceType: string; sourceId: string };

export function PostedJournalDetail({ id }: { id: string }) {
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState<{ id: string; journal?: Journal; error?: string }>();
  useEffect(() => {
    const controller = new AbortController();
    api<{ data: { journals: Journal[] } }>(`/search/related-entries?q=${encodeURIComponent(id)}`, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setResult({ id, journal: data.journals?.find((entry) => entry.id === id) }); })
      .catch((error: Error) => { if (!controller.signal.aborted) setResult({ id, error: error.message }); });
    return () => controller.abort();
  }, [id, revision]);
  const journal = result?.id === id ? result.journal : undefined;
  if (!journal) return <><PageHeader title="Jurnal Umum"><Link className="button" href="/finance/journals">Kembali</Link></PageHeader>
    <p className="notice" role={result?.id === id ? "alert" : "status"}>{result?.id === id ? result.error ?? "Jurnal tidak tersedia." : "Memuat jurnal…"}</p></>;
  const source = journal.sourceType === "journal_draft" ? `/finance/journals?document=${encodeURIComponent(journal.sourceId)}`
    : documentHref(journal.sourceType.toLowerCase(), journal.sourceId);
  return <DetailLayout list={{ label: "Jurnal Umum", href: "/finance/journals" }} title={journal.number}
    identity={{ entity: "journal_entry", id, branchId: journal.branchId }} status={<Status tone="good">Terposting</Status>}
    reload={() => setRevision((value) => value + 1)} related={source && <p className="detail-context"><Link href={source}>Buka dokumen sumber</Link></p>}
    reports={<Link href={`/finance/general-ledger?fromDate=${journal.postingDate}&toDate=${journal.postingDate}&journalNumber=${encodeURIComponent(journal.number)}`}>Buku besar</Link>}>
    <DetailSection title="Informasi jurnal"><dl className="detail-grid">
      <div><dt>Nomor</dt><dd>{journal.number}</dd></div>
      <div><dt>Tanggal posting</dt><dd>{showDate(journal.postingDate)}</dd></div>
      <div><dt>Keterangan</dt><dd>{journal.memo || "—"}</dd></div>
    </dl></DetailSection>
  </DetailLayout>;
}
