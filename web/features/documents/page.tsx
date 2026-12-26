"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { ArrowLeft, CircleAlert, Ellipsis, Printer, ShieldAlert } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { DocumentForm, FormFields, readFormValues, type Field } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError, has, type SessionUser } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { documents } from "@/lib/navigation";
import { documentStatuses, field, options, reason } from "@/lib/screen-fields";
import { DocumentActivity } from "./activity";
import { displayDate, documentApiPath, documentHref, documentStatus, documentTitle, type FoundationDocument, type LedgerEvent } from "./model";
import "@/components/document-page.css";

type Transition = "submit" | "approve" | "reject" | "post" | "cancel" | "amend";
type Problem = { message: string; status?: number };

const transitions: Record<Transition, { label: string; description: string; needsReason?: boolean; idempotent?: boolean }> = {
  submit: { label: "Ajukan", description: "Dokumen akan masuk antrean persetujuan." },
  approve: { label: "Setujui", description: "Dokumen yang disetujui siap diposting." },
  reject: { label: "Tolak", description: "Dokumen kembali ke draft. Alasan penolakan dicatat dalam audit.", needsReason: true },
  post: {
    label: "Posting", idempotent: true,
    description: "Dokumen mendapat nomor resmi dan satu peristiwa debit serta kredit dicatat. Stok dan reservasi tidak berubah.",
  },
  cancel: {
    label: "Batalkan dokumen", needsReason: true, idempotent: true,
    description: "Nilai buku besar dinetralkan dengan peristiwa pembalik. Nomor dokumen dan riwayatnya tetap tercatat. Stok dan reservasi tidak berubah.",
  },
  amend: { label: "Buat revisi", description: "Draft baru akan menaut ke dokumen yang dibatalkan." },
};

function allowedTransitions(doc: FoundationDocument, user: SessionUser): Transition[] {
  const canCreate = has(user, "documents:create");
  const canPost = has(user, "documents:post");
  switch (doc.status) {
    case "draft": return [...(canCreate ? ["submit" as const] : []), ...(canPost ? ["post" as const] : [])];
    case "pending_approval":
      if (!has(user, "documents:approve")) return [];
      return doc.createdBy && doc.createdBy !== user.id ? ["approve", "reject"] : ["reject"];
    case "approved": return canPost ? ["post"] : [];
    case "posted": return has(user, "documents:cancel") ? ["cancel"] : [];
    case "cancelled": return canCreate ? ["amend"] : [];
    default: return [];
  }
}

function draftFields(branches: ReturnType<typeof options>, creating: boolean, source?: FoundationDocument | null): Field[] {
  return [
    ...(creating ? [
      field("docType", "Jenis dokumen", { required: true, value: source?.docType ?? "DOC_TEST" }),
      field("branchId", "Cabang", { kind: "select", options: branches, required: true, value: source?.branchId ?? (branches.length === 1 ? branches[0].value : "") }),
    ] : []),
    field("docDate", "Tanggal dokumen", { kind: "date", required: true, value: source?.docDate }),
    field("postingDate", "Tanggal posting", { kind: "date", required: true, value: source?.postingDate }),
    field("totalAmount", "Total", { kind: "decimal", required: true, value: source?.totalAmount ?? "0.00" }),
    field("notes", "Catatan", { kind: "textarea", value: source?.notes }),
  ];
}

function asProblem(error: unknown): Problem {
  return error instanceof ApiError ? { status: error.status, message: error.message } :
    { message: error instanceof Error ? error.message : "Perubahan gagal disimpan. Coba lagi." };
}

function keyForRequest() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, "0")).join("");
}

export function DocumentPage({ id }: { id?: string }) {
  const user = useSession();
  const copyFrom = useSearchParams().get("salin") || undefined;
  const canView = has(user, "documents:view");
  const canCreate = has(user, "documents:create") && user.branches.length > 0;
  if (!canView || (!id && !canCreate)) return <>
    <PageHeader title="Dokumen" />
    <EmptyState icon={ShieldAlert} title="Akses ditolak" description="Akun Anda tidak memiliki izin atau akses cabang untuk membuka halaman ini."
      action={<Link className="button" href={canView ? documents.path : "/"}>Kembali</Link>} />
  </>;
  return <DocumentWorkspace key={id || copyFrom || "new"} id={id} copyFrom={id ? undefined : copyFrom} user={user} />;
}

function DocumentWorkspace({ id, copyFrom, user }: { id?: string; copyFrom?: string; user: SessionUser }) {
  const router = useRouter();
  const sourceId = id ?? copyFrom;
  const [doc, setDoc] = useState<FoundationDocument>();
  const [readProblem, setReadProblem] = useState<Problem>();
  const [refreshing, setRefreshing] = useState(false);
  const [problem, setProblem] = useState<Problem>();
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);
  const [formVersion, setFormVersion] = useState(0);
  const [editing, setEditing] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [action, setAction] = useState<Transition>();
  const [tab, setTab] = useState<"details" | "ledger">("details");
  const form = useRef<HTMLFormElement>(null);
  const summary = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const actionTrigger = useRef<HTMLElement>(null);
  const savingLock = useRef(false);
  const retry = useRef<{ request: string; key: string }>(null);
  const creating = !id;
  const canCreate = has(user, "documents:create");
  const canReadLedger = !creating && has(user, "accounting:view") && (doc?.status === "posted" || doc?.status === "cancelled");
  const canChangeData = !creating && canCreate && doc && ["draft", "pending_approval", "approved"].includes(doc.status);
  const showForm = creating || !!(canChangeData && (doc?.status === "draft" || editing));
  const actions = id && doc ? allowedTransitions(doc, user) : [];
  const primaryAction = actions.find((name) => name !== "cancel" && name !== "amend");
  const showSave = showForm && (creating || dirty || editing || saving || !primaryAction);
  const showActions = !creating && !dirty && !editing && !saving && !!doc;
  const canPost = showActions && actions.includes("post");
  const fields = draftFields(options(user.branches), creating, doc);

  useEffect(() => {
    if (!sourceId) return;
    const controller = new AbortController();
    api<{ data: FoundationDocument }>(documentApiPath(sourceId), { signal: controller.signal })
      .then(({ data }) => {
        if (!controller.signal.aborted) {
          setDoc(data);
          setReadProblem(undefined);
          setRefreshing(false);
        }
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted) return;
        const failure = asProblem(error);
        if (failure.status === 403 || failure.status === 404) setDoc(undefined);
        setReadProblem(failure);
        setRefreshing(false);
      });
    return () => controller.abort();
  }, [sourceId, revision]);

  useEffect(() => {
    if (!dirty) return;
    function beforeUnload(event: BeforeUnloadEvent) {
      event.preventDefault();
    }
    function checkNavigation(event: MouseEvent) {
      if (!(event.target instanceof Element) || event.button !== 0 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
      const link = event.target.closest<HTMLAnchorElement>("a[href]");
      if (!link || link.target === "_blank" || link.hasAttribute("download") || link.href === window.location.href) return;
      if (!window.confirm("Buang perubahan yang belum disimpan?")) {
        event.preventDefault();
        event.stopPropagation();
      }
    }
    window.addEventListener("beforeunload", beforeUnload);
    document.addEventListener("click", checkNavigation, true);
    return () => {
      window.removeEventListener("beforeunload", beforeUnload);
      document.removeEventListener("click", checkNavigation, true);
    };
  }, [dirty]);

  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (!(event.metaKey || event.ctrlKey) || event.altKey || event.shiftKey || event.repeat || document.querySelector("dialog[open]")) return;
      if (event.key.toLowerCase() === "s" && showForm) {
        event.preventDefault();
        if (showSave && !savingLock.current) form.current?.requestSubmit();
      } else if (event.key === "Enter" && (canPost || dirty)) {
        event.preventDefault();
        if (canPost) {
          actionTrigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
          setProblem(undefined);
          setNotice("");
          setAction("post");
        }
      }
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, [canPost, dirty, showForm, showSave]);

  function reload() {
    if (dirty && !window.confirm("Muat ulang dan buang perubahan yang belum disimpan?")) return;
    setAction(undefined);
    setReadProblem(undefined);
    setProblem(undefined);
    setDirty(false);
    setEditing(false);
    setDoc(undefined);
    setFormVersion((value) => value + 1);
    setRevision((value) => value + 1);
  }

  function showProblem(next: Problem, focus = true) {
    setProblem(next);
    if (focus) window.requestAnimationFrame(() => summary.current?.focus());
  }

  async function saveDraft(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (savingLock.current || !showForm || (!creating && !dirty)) return;
    let values: Record<string, unknown>;
    try {
      values = readFormValues(event.currentTarget, fields);
    } catch (error) {
      showProblem(asProblem(error));
      return;
    }
    if (typeof values.totalAmount === "string" && values.totalAmount.startsWith("-") && /[1-9]/.test(values.totalAmount)) {
      showProblem({ status: 400, message: "Total tidak boleh negatif." });
      return;
    }
    setProblem(undefined);
    setNotice("");
    savingLock.current = true;
    setSaving(true);
    let navigating = false;
    try {
      const { data } = await api<{ data: FoundationDocument }>(id ? documentApiPath(id) : "/documents", {
        method: creating ? "POST" : "PUT",
        body: JSON.stringify(creating ? values : { ...values, version: doc?.version }),
      });
      setDirty(false);
      setEditing(false);
      if (creating) {
        navigating = true;
        router.replace(documentHref(data.id));
      }
      else {
        setDoc(data);
        setFormVersion((value) => value + 1);
        setNotice("Draft tersimpan.");
      }
    } catch (error) {
      showProblem(asProblem(error));
    } finally {
      if (!navigating) {
        savingLock.current = false;
        setSaving(false);
      }
    }
  }

  function openAction(next: Transition) {
    actionTrigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    setProblem(undefined);
    setNotice("");
    setAction(next);
  }

  function closeAction() {
    setAction(undefined);
    window.requestAnimationFrame(() => {
      const trigger = actionTrigger.current;
      if (trigger?.isConnected && trigger !== document.body) trigger.focus();
      else heading.current?.focus();
    });
  }

  async function changeStatus(values: Record<string, unknown>) {
    if (!doc || !action) return;
    const path = `${documentApiPath(doc.id)}/${action}`;
    const body = JSON.stringify(action === "amend" ? {} : { ...values, version: doc.version });
    let idempotencyKey: string | undefined;
    if (transitions[action].idempotent) {
      const request = `${path}:${body}`;
      if (retry.current?.request !== request) retry.current = { request, key: keyForRequest() };
      idempotencyKey = retry.current.key;
    }
    try {
      const { data } = await api<{ data: FoundationDocument }>(path, {
        method: "POST", body, headers: idempotencyKey ? { "Idempotency-Key": idempotencyKey } : undefined,
      });
      setAction(undefined);
      setProblem(undefined);
      retry.current = null;
      if (action === "amend") router.push(documentHref(data.id));
      else {
        setDoc(data);
        setNotice(`Status dokumen: ${documentStatuses[data.status]}.`);
        if (action === "post" || action === "cancel") {
          setRefreshing(true);
          setRevision((value) => value + 1);
        }
        window.requestAnimationFrame(() => heading.current?.focus());
      }
    } catch (error) {
      showProblem(asProblem(error), false);
      throw error;
    }
  }

  if (sourceId && !doc) return <>
    <PageHeader title={creating ? "Salin dokumen" : "Dokumen"} />
    {readProblem ? <EmptyState icon={CircleAlert}
      title={readProblem.status === 403 ? "Akses ditolak" : readProblem.status === 404 ? "Dokumen tidak ditemukan" : "Dokumen gagal dimuat"}
      description={readProblem.message}
      action={readProblem.status === 403 || readProblem.status === 404 ?
        <Link className="button" href={documents.path}>Kembali ke daftar</Link> :
        <button className="button" onClick={reload}>Coba lagi</button>} /> :
      <EmptyState icon={documents.icon} title="Memuat dokumen…" />}
  </>;

  const detailsVisible = !canReadLedger || tab === "details";
  const branch = doc ? user.branches.find(({ id }) => id === doc.branchId)?.name ?? "—" : "—";
  const lockMessage = problem?.status === 422 ? problem.message : undefined;
  const conflict = problem?.status === 409;

  return <>
    <header className="page-header document-header">
      <div className="document-heading">
        <Link href={documents.path} className="document-back"><ArrowLeft aria-hidden="true" /> Dokumen</Link>
        <span className="muted" aria-hidden="true">/</span>
        <h1 ref={heading} tabIndex={-1}>{creating ? "Draft baru" : doc && documentTitle(doc)}</h1>
        {creating ? <Status>Draft</Status> : doc && documentStatus.render?.({ id: doc.id, status: doc.status })}
        {dirty && <span className="muted" role="status">Belum disimpan</span>}
      </div>
      <div className="header-actions document-actions">
        {showActions && doc && <>
          <details className="menu" onKeyDown={(event) => {
            if (event.key === "Escape" && event.currentTarget.open) {
              event.currentTarget.open = false;
              event.currentTarget.querySelector("summary")?.focus();
            }
          }}>
            <summary className="button icon-button" aria-label="Opsi dokumen"><Ellipsis /></summary>
            <div className="popover">
              {canCreate && <Link href={`/documents/new?salin=${encodeURIComponent(doc.id)}`}>Salin ke draft</Link>}
              {canChangeData && doc.status !== "draft" && <button onClick={(event) => {
                closeMenu(event.currentTarget);
                setEditing(true);
                setProblem(undefined);
              }}>Ubah dokumen</button>}
              {actions.filter((name) => name !== primaryAction).map((name) => <button type="button" key={name}
                aria-keyshortcuts={name === "post" ? "Control+Enter Meta+Enter" : undefined}
                onClick={(event) => {
                  closeMenu(event.currentTarget);
                  openAction(name);
                }}>{transitions[name].label}</button>)}
              <button type="button" onClick={(event) => { closeMenu(event.currentTarget); reload(); }}>Segarkan</button>
            </div>
          </details>
          {(doc.status === "posted" || doc.status === "cancelled") &&
            <button className="button outline" onClick={() => window.print()}><Printer /> Cetak</button>}
        </>}
        {editing && <button className="button" disabled={saving} onClick={() => {
          if (dirty && !window.confirm("Buang perubahan yang belum disimpan?")) return;
          setDirty(false);
          setEditing(false);
          setProblem(undefined);
        }}>Batal ubah</button>}
        {showSave ? <button className="button primary" form="draft-document" type="submit" disabled={saving || (!creating && !dirty)}
          aria-keyshortcuts="Control+S Meta+S">{saving ? "Menyimpan…" : "Simpan draft"}</button> :
          showActions && primaryAction && <button className="button primary"
            aria-keyshortcuts={primaryAction === "post" ? "Control+Enter Meta+Enter" : undefined}
            onClick={() => openAction(primaryAction)}>{transitions[primaryAction].label}</button>}
      </div>
    </header>
    <div className="document-content">
      {!creating && doc?.amendedFromId && <nav className="document-related" aria-label="Dokumen terkait">
        <Link href={documentHref(doc.amendedFromId)} className="document-link">Dokumen asal <span className="document-count">1</span></Link>
      </nav>}
      <div ref={summary} tabIndex={-1} className="document-summary">
        {problem && <div className="form-message" role="alert">
          <p>{problem.message}</p>
          {conflict && <button className="button" onClick={reload}>Muat ulang dokumen</button>}
        </div>}
        {readProblem && <div className="form-message" role="alert">
          <p>{readProblem.message}</p><button className="button" onClick={reload}>Muat ulang dokumen</button>
        </div>}
        {notice && <p className="document-notice muted" role="status">{notice}</p>}
      </div>
      {canReadLedger && <nav className="document-tabs" aria-label="Bagian dokumen">
        <button className="button" aria-pressed={detailsVisible} onClick={() => setTab("details")}>Rincian</button>
        <button className="button" aria-pressed={!detailsVisible} onClick={() => setTab("ledger")}>Akuntansi</button>
      </nav>}
      <section className={detailsVisible ? "document-section document-details" : "document-section document-details print-only"}
        aria-label="Rincian dokumen">
        {showForm ? <>
          {!creating && doc && <dl className="detail-grid document-fields">
            <Detail label="Jenis dokumen">{doc.docType}</Detail><Detail label="Cabang">{branch}</Detail>
          </dl>}
          {editing && <p className="muted document-hint">Menyimpan perubahan mengembalikan dokumen ke draft dan mereset persetujuan.</p>}
          <form id="draft-document" ref={form} key={formVersion} onSubmit={saveDraft}
            onChange={() => { setDirty(true); if (problem?.status === 400 || lockMessage) setProblem(undefined); }}
            onInvalid={() => showProblem({ status: 400, message: "Periksa isian yang ditandai pada form." }, false)}>
            <fieldset className="form-fields document-fields" disabled={saving}>
              <FormFields fields={fields.map((item) => lockMessage && item.name === "postingDate" ? { ...item, hint: lockMessage } : item)}
                onChange={() => setDirty(true)} />
            </fieldset>
          </form>
        </> : doc && <dl className="detail-grid document-fields">
          <Detail label="Jenis dokumen">{doc.docType}</Detail>
          <Detail label="Cabang">{branch}</Detail>
          <Detail label="Tanggal dokumen">{displayDate(doc.docDate)}</Detail>
          <Detail label="Tanggal posting" error={lockMessage}>{displayDate(doc.postingDate)}</Detail>
          <Detail label="Catatan" wide>{doc.notes}</Detail>
          {doc.cancelReason && <Detail label="Alasan pembatalan" wide>{doc.cancelReason}</Detail>}
        </dl>}
        {!showForm && doc && <dl className="document-total numeric">
          <dt>Total</dt><dd>{doc.currency} {formatDecimal(doc.totalAmount)}</dd>
        </dl>}
      </section>
      {canReadLedger && doc && !detailsVisible && <section className="document-section" aria-label="Peristiwa buku besar">
        {refreshing ? <p className="muted" role="status">Memuat peristiwa buku besar…</p> :
          doc.ledgerEvents?.length ? <DataTable title="Peristiwa buku besar" rows={doc.ledgerEvents} columns={ledgerColumns} /> :
          <p className="muted">Belum ada peristiwa buku besar yang dapat ditampilkan.</p>}
      </section>}
      {!creating && doc && <DocumentActivity doc={doc} user={user} />}
    </div>
    {action && <DocumentForm title={transitions[action].label} description={transitions[action].description}
      submitLabel={transitions[action].label} fields={transitions[action].needsReason ? [reason(true)] : []}
      onClose={closeAction} onSave={changeStatus} onReload={reload} />}
  </>;
}

function closeMenu(button: HTMLButtonElement) {
  const menu = button.closest("details");
  if (menu) {
    menu.open = false;
    menu.querySelector("summary")?.focus();
  }
}

function Detail({ label, children, wide, error }: { label: string; children: ReactNode; wide?: boolean; error?: string }) {
  return <div className={wide ? "wide" : undefined}>
    <dt>{label}</dt><dd>{children || "—"}</dd>
    {error && <dd className="document-field-error">{error}</dd>}
  </div>;
}

const ledgerColumns = [
  { key: "purpose", label: "Peristiwa", render: (row: LedgerEvent) => row.purpose === "post" ? "Posting" : row.purpose === "reverse" ? "Pembalik pembatalan" : "Peristiwa buku besar" },
  { key: "postingDate", label: "Tanggal posting", render: (row: LedgerEvent) => displayDate(row.postingDate) },
  { key: "debit", label: "Debit", numeric: true, render: (row: LedgerEvent) => formatDecimal(row.debit) },
  { key: "credit", label: "Kredit", numeric: true, render: (row: LedgerEvent) => formatDecimal(row.credit) },
];
