"use client";

import { useEffect, useRef, useState, type FormEvent, useCallback } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { CircleAlert, Download, Printer } from "lucide-react";
import { FormFields, readFormValues } from "@/components/document-form";
import { DetailLayout, DetailSection, useDetailNeighbors } from "@/components/detail-layout";
import { PageHeader } from "@/components/page-header";
import { ResourceList, display, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { EmptyState } from "@/components/table";
import { api, ApiError, has } from "@/lib/api";
import { settings } from "@/lib/navigation";
import { activeStatus, choices, field, pairs, q, withValues } from "@/lib/screen-fields";
import "@/components/document-page.css";
import { confirmDialog, guardLink } from "@/lib/confirm";
import { Toast } from "@/components/toast";

const branches = settings.find((item) => item.path === "/settings/branches")!;
const columns = [...pairs({ code: "Kode", name: "Nama", nitku: "NITKU", docSeries: "Seri dokumen" }), activeStatus];
const descriptions = pairs({ address: "Alamat", phone: "Telepon" });
const fields = [
  field("code", "Kode", { required: true }), field("name", "Nama", { required: true }),
  field("docSeries", "Seri dokumen", { required: true }), field("nitku", "NITKU"),
  field("phone", "Telepon"), field("address", "Alamat", { kind: "textarea" }),
  field("active", "Aktif", { kind: "check", value: true }),
];

function branchHref(id: string) { return `${branches.path}/${encodeURIComponent(id)}`; }

export function BranchesScreen() {
  const user = useSession();
  const canCreate = has(user, "branches:create");
  return <ResourceList screen={branches} config={{
    endpoint: "/branches", item: "Cabang", columns,
    detailHref: (row) => branchHref(row.id),
    createHref: canCreate ? `${branches.path}/new` : undefined,
    filters: [q(), { key: "active", label: "Semua status", options: choices({ true: "Aktif", false: "Nonaktif" }) }],
  }} />;
}

export function BranchPage({ id }: { id?: string }) {
  const user = useSession();
  const router = useRouter();
  const neighbors = useDetailNeighbors(branches.path, id);
  const canView = has(user, "branches:view");
  const canEdit = has(user, "branches:create");
  const allowed = id ? canView : canEdit;
  const endpoint = id ? `/branches/${encodeURIComponent(id)}` : "/branches";
  const [row, setRow] = useState<Row>();
  const [loadError, setLoadError] = useState<Error>();
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);
  const [editing, setEditing] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const pendingSave = useRef(false);
  const form = useRef<HTMLFormElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const summary = useRef<HTMLDivElement>(null);
  const showForm = !id || editing;

  useEffect(() => {
    if (!id || !allowed) return;
    const controller = new AbortController();
    api<{ data: Row }>(endpoint, { signal: controller.signal }).then(({ data }) => {
      if (!controller.signal.aborted) setRow(data);
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setLoadError(error);
    });
    return () => controller.abort();
  }, [allowed, endpoint, id, revision, user.id]);

  useEffect(() => {
    if (!showForm) return;
    function keyboard(event: KeyboardEvent) {
      if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey || event.key.toLowerCase() !== "s") return;
      event.preventDefault();
      if (!event.repeat && (!id || dirty) && !pendingSave.current) form.current?.requestSubmit();
    }
    function beforeUnload(event: BeforeUnloadEvent) {
      if (dirty) event.preventDefault();
    }
    function checkNavigation(event: MouseEvent) {
      if (!(event.target instanceof Element) || event.button !== 0 || event.metaKey || event.ctrlKey || event.altKey || event.shiftKey) return;
      const link = event.target.closest<HTMLAnchorElement>("a[href]");
      if (!link || link.target === "_blank" || link.hasAttribute("download") || link.href === window.location.href) return;
      if (pendingSave.current) {
        event.preventDefault();
        event.stopPropagation();
      } else if (dirty) guardLink(event, link, "Buang perubahan yang belum disimpan?");
    }
    window.addEventListener("keydown", keyboard);
    window.addEventListener("beforeunload", beforeUnload);
    document.addEventListener("click", checkNavigation, true);
    return () => {
      window.removeEventListener("keydown", keyboard);
      window.removeEventListener("beforeunload", beforeUnload);
      document.removeEventListener("click", checkNavigation, true);
    };
  }, [dirty, id, showForm]);

  useEffect(() => {
    if (problem) summary.current?.focus();
  }, [problem]);

  useEffect(() => {
    if (editing) form.current?.querySelector<HTMLInputElement>('input[name="name"]')?.focus();
  }, [editing]);

  const formFields = id ? withValues(fields.filter(({ name }) => name !== "code"), row) : fields;

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pendingSave.current || (id && !dirty)) return;
    pendingSave.current = true;
    setSaving(true);
    setProblem("");
    try {
      const values = readFormValues(event.currentTarget, formFields);
      const body = id && row ? Object.fromEntries(Object.entries(values).filter(([key, value]) => {
        const baseline = row[key];
        return value !== (typeof baseline === "boolean" ? baseline : String(baseline ?? "").trim());
      })) : values;
      if (id && !Object.keys(body).length) {
        setDirty(false);
        setEditing(false);
        heading.current?.focus();
        return;
      }
      const { data } = await api<{ data: Row }>(endpoint, {
        method: id ? "PUT" : "POST", body: JSON.stringify(body),
      });
      setDirty(false);
      if (!id) {
        router.replace(canView ? branchHref(data.id) : "/");
      } else {
        setRow(data);
        setEditing(false);
        setNotice("Perubahan cabang tersimpan.");
        heading.current?.focus();
      }
    } catch (failure) {
      setProblem((failure as Error).message);
    } finally {
      pendingSave.current = false;
      setSaving(false);
    }
  }

  if (!allowed || (id && (!row || row.id !== id))) {
    const status = loadError instanceof ApiError ? loadError.status : undefined;
    const denied = !allowed || status === 403;
    const returnLink = <Link className="button" href={canView ? branches.path : "/"}>Kembali</Link>;
    return <><PageHeader title="Cabang" />
      {denied || loadError ? <EmptyState icon={CircleAlert}
        title={denied ? "Akses ditolak" : status === 404 ? "Cabang tidak ditemukan" : "Cabang gagal dimuat"}
        description={loadError?.message ?? "Akun Anda tidak memiliki hak untuk membuka halaman ini."}
        action={denied || status === 404 ? returnLink : <button className="button" onClick={() => {
          setLoadError(undefined);
          setRevision((value) => value + 1);
        }}>Coba lagi</button>} />
        : <EmptyState icon={branches.icon} title="Memuat cabang…" />}
    </>;
  }

  const details = [...columns.filter(({ key }) => key !== "active"), ...descriptions];
  const canExport = has(user, ["branches:export", "audit_log:export"]);
  return <>
    <DetailLayout list={{ label: "Cabang", href: canView ? branches.path : "/" }} title={row ? String(row.code) : "Cabang baru"}
      status={showForm ? <span className="badge warn">Belum disimpan</span> : row && activeStatus.render?.(row)}
      identity={id && row ? { entity: "branch", id, branchId: id } : undefined}
      headingRef={heading} editing={showForm} {...neighbors}
      reload={() => setRevision((value) => value + 1)} createHref={canEdit ? `${branches.path}/new` : undefined}
      print={!showForm && row && <a className="button outline" href={`/api${endpoint}/pdf`} target="_blank" rel="noopener noreferrer"><Printer /> Cetak</a>}
      actions={[
        !showForm && row && canExport && <a key="csv" className="button outline" href={`/api${endpoint}/export`}><Download /> Unduh CSV</a>,
        editing && <button key="cancel" className="button" disabled={saving} onClick={async () => {
          if (dirty && !await confirmDialog("Buang perubahan yang belum disimpan?")) return;
          setEditing(false);
          setDirty(false);
          setProblem("");
          heading.current?.focus();
        }}>Batal ubah</button>,
      ]}
      primary={showForm ? <button className="button primary" type="submit" form="branch-form"
        aria-keyshortcuts="Control+S Meta+S" disabled={saving || (!!id && !dirty)}>{saving ? "Menyimpan…" : "Simpan"}</button>
        : canEdit && <button className="button primary" onClick={() => { setNotice(""); setEditing(true); }}>Ubah cabang</button>}>
    <div className="document-content">
      {problem && <div ref={summary} tabIndex={-1} className="document-summary">
        <p className="form-message" role="alert">{problem}</p>
      </div>}
      <Toast message={notice} onShown={clearNotice} />
      <DetailSection title="Informasi cabang">
        {showForm ? <form id="branch-form" ref={form} onSubmit={save} onChange={() => { setDirty(true); setProblem(""); }}>
          <fieldset className="form-fields document-fields" disabled={saving}>
            <FormFields fields={formFields} />
          </fieldset>
        </form> : row && <dl className="detail-grid document-fields">
          {details.map(({ key, label }) => <div key={key}><dt>{label}</dt><dd>{display(row[key])}</dd></div>)}
          <div><dt>Gudang default</dt><dd>{row.defaultWarehouseId ? "Sudah ditetapkan" : "Belum ditetapkan"}</dd></div>
        </dl>}
      </DetailSection>
    </div>
    </DetailLayout>
  </>;
}
