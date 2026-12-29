"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { Children, useEffect, useState, type ReactNode, type Ref, useCallback } from "react";
import { ArrowLeft, ChevronLeft, ChevronRight, Ellipsis, PanelRight } from "lucide-react";
import { ActionMenu, copyLink } from "./action-menu";
import { DocumentContext, RelatedDocuments } from "./document-context";
import { CommentsPanel } from "./comments-panel";
import { toast } from "@/lib/toast";
import { Toast } from "@/components/toast";

export type DetailIdentity = {
  entity: string; id: string; branchId?: string; updatedAt?: string; createdAt?: string; postedAt?: string;
};

export function DetailSection({ title, children, closed = false }: { title: string; children: ReactNode; closed?: boolean }) {
  return <details className="detail-section" open={!closed}>
    <summary>{title}</summary>
    {children}
  </details>;
}

export function DetailLayout({ list, title, status, identity, children, actions, primary, print, reload, createHref,
  href, previous, next, reports, tabs = [], related, sidebar, editing, onBack, headingRef, formTabs }: {
  list: { label: string; href: string }; title: string; status?: ReactNode; identity?: DetailIdentity; children: ReactNode;
  actions?: ReactNode; primary?: ReactNode; print?: ReactNode; reload?: () => void; createHref?: string; href?: string;
  previous?: () => void; next?: () => void; reports?: ReactNode; tabs?: { label: string; content: ReactNode }[];
  formTabs?: { labels: string[]; active: string; onChange: (label: string) => void };
  related?: ReactNode; sidebar?: ReactNode; editing?: boolean; onBack?: () => void; headingRef?: Ref<HTMLHeadingElement>;
}) {
  const [tab, setTab] = useState("Rincian");
  const [panel, setPanel] = useState(true);
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const context = !editing && identity;
  const entries = [...(context || related ? [{
    label: "Terkait", content: <>{context && <RelatedDocuments identity={context} />}{related}</>,
  }] : []), ...tabs];
  const formLabels = formTabs?.labels ?? ["Rincian"];
  const labels = [...formLabels, ...entries.map(({ label }) => label)];
  const selected = formTabs?.active ?? tab;
  const active = labels.includes(selected) && (!editing || formTabs) ? selected : "Rincian";
  const showForm = formLabels.includes(active);

  return <>
    <header className="page-header document-header">
      <div className="document-heading">
        <Link href={list.href} className="document-back" onClick={onBack ? (event) => { event.preventDefault(); onBack(); } : undefined}><ArrowLeft />{list.label}</Link>
        <span className="muted" aria-hidden="true">/</span><h1 ref={headingRef} tabIndex={headingRef ? -1 : undefined}>{title}</h1>{status}
      </div>
      <div className="header-actions document-actions">
        {!editing && previous && <button type="button" className="button icon-button" aria-label="Sebelumnya" title="Sebelumnya" onClick={previous}><ChevronLeft /></button>}
        {!editing && next && <button type="button" className="button icon-button" aria-label="Berikutnya" title="Berikutnya" onClick={next}><ChevronRight /></button>}
        {reports && <ActionMenu label="Lihat">{reports}</ActionMenu>}
        {Children.toArray(actions).length > 0 && <ActionMenu label="Aksi">{actions}</ActionMenu>}
        {!editing && <ActionMenu label="Opsi dokumen" icon={<Ellipsis />}>
          {reload && <button type="button" onClick={reload}>Muat ulang</button>}
          <button type="button" onClick={() => void copyLink(href ?? window.location.href)
            .then(() => setNotice("Tautan disalin."), () => toast("Tautan gagal disalin.", "warn"))}>Salin tautan</button>
          {print}
          {createHref && <Link href={createHref}>Buat baru</Link>}
        </ActionMenu>}
        {context && <button className="button icon-button" type="button" aria-label="Panel dokumen" title="Panel dokumen" aria-pressed={panel} onClick={() => setPanel(!panel)}><PanelRight /></button>}
        {primary}
      </div>
    </header>
    <Toast message={notice} onShown={clearNotice} />
    {labels.length > 1 && <div className="tabs doc-tabs detail-tabs" role="tablist" aria-label="Bagian dokumen">
      {labels.map((label) => <button key={label} type="button" role="tab" aria-selected={active === label} onClick={() => formTabs ? formTabs.onChange(label) : setTab(label)}>{label}</button>)}
    </div>}
    <div className={context && panel ? "detail-layout with-panel" : "detail-layout"}>
      <div className="detail-main">
        <div role={labels.length > 1 ? "tabpanel" : undefined}
          aria-label={showForm && labels.length > 1 ? active : undefined} hidden={!showForm}>{children}</div>
        {entries.map(({ label, content }) => <div key={label} role={labels.length > 1 ? "tabpanel" : undefined} aria-label={label} hidden={label !== active}>
          {label === active && content}
        </div>)}
        {context && <CommentsPanel entity={context.entity} entityId={context.id} branchId={context.branchId} postedAt={context.postedAt} updatedAt={context.updatedAt} />}
      </div>
      {context && panel && <aside className="detail-sidebar" aria-label="Panel dokumen">
        <div className="detail-avatar" aria-hidden="true">{title.trim().split(/\s+/).slice(0, 2).map((word) => word[0]).join("").toUpperCase()}</div>
        {print}
        {sidebar}
        <DocumentContext identity={context} />
      </aside>}
    </div>
  </>;
}

export function rememberDetailList(path: string, hrefs: string[]) {
  try { sessionStorage.setItem(`sirkula:neighbors:${path}`, JSON.stringify(hrefs)); }
  catch { /* navigasi tetap dapat dipakai tanpa penyimpanan sesi */ }
}

export function useDetailNeighbors(path: string, id?: string) {
  const router = useRouter();
  const [hrefs, setHrefs] = useState<string[]>([]);
  useEffect(() => {
    try {
      const values = JSON.parse(sessionStorage.getItem(`sirkula:neighbors:${path}`) ?? "[]") as string[];
      setHrefs(values.filter((href) => typeof href === "string" && href.startsWith(path + "/")));
    } catch { setHrefs([]); }
  }, [path]);
  const position = id ? hrefs.indexOf(`${path}/${encodeURIComponent(id)}`) : -1;
  return {
    previous: position > 0 ? () => router.push(hrefs[position - 1]) : undefined,
    next: position >= 0 && position < hrefs.length - 1 ? () => router.push(hrefs[position + 1]) : undefined,
  };
}
