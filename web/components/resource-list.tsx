"use client";

import { useEffect, useRef, useState, type ReactNode } from "react";
import { useSearchParams } from "next/navigation";
import Link from "next/link";
import { CircleAlert, Ellipsis, List, Plus, RefreshCw, SearchX, ArrowLeft, ChevronLeft, ChevronRight } from "lucide-react";
import { api, apiAll, ApiError } from "@/lib/api";
import type { Screen } from "@/lib/navigation";
import { DocumentForm, type Field } from "./document-form";
import { FilterBar, type Filter } from "./filter-bar";
import { PageHeader } from "./page-header";
import { StructuredValue } from "./structured-value";
import { DataTable, EmptyState, type Column } from "./table";
import { ExportButton } from "./export-button";
import { canImportKind, type ExportEntity } from "@/lib/data-transfer";
import { Select } from "@/components/select";
import { completeRows } from "@/lib/row-names";
import { useSession } from "@/components/session";

export type Row = { id: string; [key: string]: unknown };
export type Pair = { key: string; label: string; numeric?: boolean; render?: (row: Row) => ReactNode };
export type Edit = {
  title: string;
  path: string;
  method?: "POST" | "PUT";
  description?: string;
  label?: string;
  fields: Field[];
  extra?: Record<string, unknown>;
  idempotent?: boolean;
  renderErrorDetails?: (details: unknown) => ReactNode;
  successMessage?: string;
  versioned?: boolean;
  fullHref?: string;
  mapValues?: (values: Record<string, unknown>) => Record<string, unknown>;
};
export type Action = { label: string; href: string; newTab?: boolean } | { label: string; edit: () => Edit | Promise<Edit> };
export type ListConfig = {
  endpoint: string;
  item: string;
  columns: Pair[];
  details?: Pair[];
  detailEndpoint?: (row: Row) => string;
  detailHref?: (row: Row) => string;
  wideDetail?: boolean;
  linkableDetail?: boolean;
  filters?: Filter[];
  searchKeys?: string[];
  paged?: boolean;
  single?: boolean;
  read?: (result: unknown) => { rows: Row[]; total?: number };
  /** Lengkapi atau gabungkan baris dengan data yang tidak dikirim endpoint daftar. */
  enrich?: (rows: Row[]) => Promise<Row[]>;
  create?: () => Edit | Promise<Edit>;
  createHref?: string;
  createLabel?: string;
  actions?: (row: Row) => Action[];
  headerAction?: (filters: URLSearchParams) => ReactNode;
  exportEntity?: ExportEntity;
  importKind?: string;
  detailContent?: (row: Row, reload: () => Promise<void>) => ReactNode;
  toolbar?: ReactNode;
  renderRows?: (rows: Row[], open: (row: Row) => void) => ReactNode;
};

export function str(row: Row, key: string) {
  const value = row[key];
  return typeof value === "string" || typeof value === "number" ? String(value) : "";
}

export function display(value: unknown): ReactNode {
  if (value === null || value === undefined || value === "") return "—";
  if (typeof value === "boolean") return value ? "Ya" : "Tidak";
  if (typeof value === "object") return <StructuredValue value={value} />;
  return String(value);
}

export function labelOf(row: Row) {
  // ID database tidak pernah ditampilkan ke pengguna.
  return str(row, "name") || str(row, "docNo") || str(row, "number") || str(row, "code") || str(row, "serialNo") || str(row, "batchNo") || str(row, "itemName") || str(row, "docType") || "Rincian";
}

function readData(result: unknown, single?: boolean): { rows: Row[]; total?: number } {
  const response = result as { data?: Row | Row[] | null; total?: number; meta?: { total?: number } };
  const total = response.total ?? response.meta?.total;
  if (response.data == null && "data" in response) return { rows: [], total };
  if (single && response.data && !Array.isArray(response.data)) return { rows: [response.data] };
  if (Array.isArray(response.data)) return { rows: response.data, total };
  throw new Error("Format data yang diterima tidak sesuai.");
}

const pageSizes = [20, 100, 200];

function downloadCsv(title: string, columns: { key: string; label: string }[], rows: Row[]) {
  // Awalan kutip mencegah isi sel dibaca sebagai rumus oleh aplikasi lembar kerja.
  const cell = (value: unknown) => {
    const raw = typeof value === "object" && value !== null ? JSON.stringify(value) : String(value ?? "");
    const safe = /^[=+\-@\t\r]/.test(raw) && !/^-?\d+(\.\d+)?$/.test(raw) ? `'${raw}` : raw;
    return `"${safe.replaceAll('"', '""')}"`;
  };
  const lines = [columns.map((column) => cell(column.label)), ...rows.map((row) => columns.map((column) => cell(row[column.key])))];
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob(["\ufeff" + lines.map((line) => line.join(",")).join("\r\n")], { type: "text/csv;charset=utf-8" }));
  link.download = `${title}.csv`;
  link.click();
  URL.revokeObjectURL(link.href);
}
const collator = new Intl.Collator("id", { numeric: true, sensitivity: "base" });

export function ResourceList({ screen, config }: { screen: Screen; config: ListConfig }) {
  const params = useSearchParams();
  const filters = config.filters ?? [];
  const filterValues = Object.fromEntries(filters.map((filter) => [filter.key, params.get(filter.key) ?? ""]));
  const filtersActive = Object.values(filterValues).some(Boolean);
  const sort = params.get("urut") ?? "";
  const compact = params.get("tampilan") === "ringkas";
  const rawOffset = params.get("offset") ?? "";
  const pageSize = pageSizes.find((size) => String(size) === params.get("per")) ?? pageSizes[0];
  const user = useSession();
  const [picked, setPicked] = useState<string[]>([]);
  const offset = /^\d{1,8}$/.test(rawOffset) ? Math.floor(parseInt(rawOffset, 10) / pageSize) * pageSize : 0;
  const query = new URLSearchParams();
  for (const filter of filters) {
    const value = filterValues[filter.key].trim();
    if (value && (config.paged || filter.server)) query.set(filter.key, value);
  }
  if (config.paged) {
    query.set("limit", String(pageSize));
    query.set("offset", String(offset));
  }
  const endpoint = config.endpoint + (query.size ? `${config.endpoint.includes("?") ? "&" : "?"}${query}` : "");
  // Ekspor dan cetak memakai filter yang sama dengan yang terlihat di layar.
  const exportQuery = new URLSearchParams(Object.entries(filterValues).map(([key, value]) => [key, value.trim()]).filter(([, value]) => value));
  const configRef = useRef(config);
  useEffect(() => { configRef.current = config; }, [config]);
  const [revision, setRevision] = useState(0);
  const [loaded, setLoaded] = useState<{ endpoint: string; revision: number; rows: Row[]; total?: number; error?: Error }>();
  const [detail, setDetail] = useState<Row>();
  const [edit, setEdit] = useState<Edit>();
  const [notice, setNotice] = useState("");
  const pendingDetail = useRef<AbortController | null>(null);
  const retry = useRef<{ payload: string; key: string } | null>(null);
  const newButton = useRef<HTMLElement | null>(null);
  const opening = useRef(false);

  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey ||
        (event.code !== "KeyN" && event.key.toLowerCase() !== "n") || event.repeat ||
        !newButton.current || document.querySelector("dialog[open]")) return;
      event.preventDefault();
      newButton.current.click();
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    const timeout = window.setTimeout(async () => {
      try {
        const current = configRef.current;
        const whole = !current.paged && !current.single && !current.read;
        const result = whole
          ? await apiAll<Row>(endpoint, { signal: controller.signal })
          : await api<unknown>(endpoint, { signal: controller.signal });
        const data = current.read ? current.read(result) : readData(result, current.single);
        if (current.enrich) data.rows = await current.enrich(data.rows);
        data.rows = (await completeRows(data.rows, user.branches)).map((row, index) => row.id ? row : { ...row, id: `baris-${index}` });
        if (!controller.signal.aborted) setLoaded({ endpoint, revision, ...data });
      } catch (error) {
        if (!controller.signal.aborted) setLoaded({ endpoint, revision, rows: [], error: error as Error });
      }
    }, config.paged ? 160 : 0);
    return () => { window.clearTimeout(timeout); controller.abort(); };
  }, [endpoint, revision, config.paged]);

  useEffect(() => () => pendingDetail.current?.abort(), []);

  function update(values: Record<string, string>, replace = true) {
    const next = new URLSearchParams(window.location.search);
    for (const [key, value] of Object.entries(values)) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    const url = window.location.pathname + (next.size ? `?${next}` : "");
    if (replace) window.history.replaceState(null, "", url);
    else window.history.pushState(null, "", url);
  }

  function clear() {
    update({ ...Object.fromEntries(filters.map((filter) => [filter.key, ""])), offset: "" });
  }

  function refresh() {
    setRevision((current) => current + 1);
  }

  async function openDetail(row: Row) {
    setNotice("");
    pendingDetail.current?.abort();
    if (!config.detailEndpoint) {
      setDetail(row);
      return;
    }
    const controller = new AbortController();
    pendingDetail.current = controller;
    try {
      const result = await api<{ data: Row }>(config.detailEndpoint(row), { signal: controller.signal });
      const [full] = await completeRows([result.data], user.branches);
      if (!controller.signal.aborted) setDetail(full);
    } catch (error) {
      if (!controller.signal.aborted) setNotice((error as Error).message);
    }
  }

  const linkedId = config.linkableDetail ? params.get("document") : null;
  useEffect(() => {
    if (linkedId) void openDetail({ id: linkedId });
    // Memuat dokumen yang ditunjuk saat tautan berubah.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [linkedId]);

  async function openEdit(factory: () => Edit | Promise<Edit>) {
    if (opening.current) return;
    opening.current = true;
    setNotice("");
    try {
      const next = await factory();
      retry.current = null;
      setEdit(next);
    } catch (error) {
      setNotice((error as Error).message);
    } finally {
      opening.current = false;
    }
  }

  const current = loaded?.endpoint === endpoint && loaded.revision === revision ? loaded : undefined;
  const rows = (current?.rows ?? []).filter((row) => {
    if (config.paged) return true;
    return filters.every((filter) => {
      if (filter.server) return true;
      const value = filterValues[filter.key].trim().toLocaleLowerCase("id");
      if (!value) return true;
      const target = filter.key === "q" ? (config.searchKeys ?? ["name", "code"]).map((key) => str(row, key)).join(" ") : String(row[filter.key] ?? "");
      return filter.options ? target.toLocaleLowerCase("id") === value : target.toLocaleLowerCase("id").includes(value);
    });
  });
  if (sort === "asc" || sort === "desc") {
    rows.sort((first, second) => collator.compare(labelOf(first), labelOf(second)) * (sort === "asc" ? 1 : -1));
  }
  const create = config.create;
  const createButton = (primary: boolean) => {
    const style = `button ${primary ? "primary" : ""}`;
    const label = <><Plus /> {config.createLabel ?? `${primary ? "Tambah" : "Buat"} ${config.item}`}</>;
    const shortcut = primary ? {
      ref: (element: HTMLElement | null) => { newButton.current = element; },
      "aria-keyshortcuts": "Alt+N",
    } : {};
    if (config.createHref) return <Link className={style} href={config.createHref} {...shortcut}>{label}</Link>;
    return create && <button className={style} {...shortcut} onClick={() => void openEdit(create)}>{label}</button>;
  };
  const columns: Column<Row>[] = config.columns.map((column, index) => ({
    ...column,
    render: (row) => {
      const value = column.render ? column.render(row) : display(row[column.key]);
      if (index !== 0) return value;
      if (config.detailHref) return <Link className="cell-action" href={config.detailHref(row)}>{value}</Link>;
      return <button className="cell-action" onClick={() => void openDetail(row)}>{value}</button>;
    },
  }));
  const denied = current?.error instanceof ApiError && current.error.status === 403;

  // tanpa endpoint detail, ambil baris terbaru dari daftar supaya isi ikut berubah setelah disimpan
  const shown = config.single ? rows[0] : detail && !config.detailEndpoint ? rows.find((row) => row.id === detail.id) ?? detail : detail;
  const position = detail ? rows.findIndex((row) => row.id === detail.id) : -1;
  const detailPage = shown && <>
    <PageHeader title={config.single ? screen.title : `${screen.title} / ${labelOf(shown)}`}>
      {!edit && <>
      {!config.single && <>
      <button type="button" className="button outline" onClick={() => setDetail(undefined)}><ArrowLeft /> Kembali</button>
      <button type="button" className="button icon-button" aria-label="Sebelumnya" title="Sebelumnya" disabled={position <= 0}
        onClick={() => void openDetail(rows[position - 1])}><ChevronLeft /></button>
      <button type="button" className="button icon-button" aria-label="Berikutnya" title="Berikutnya" disabled={position < 0 || position >= rows.length - 1}
        onClick={() => void openDetail(rows[position + 1])}><ChevronRight /></button>
      </>}
      {config.actions?.(shown).map((action) => "href" in action
        ? <a key={action.label} className="button outline" href={action.href} target={action.newTab ? "_blank" : undefined}
          rel={action.newTab ? "noopener noreferrer" : undefined}>{action.label}</a>
        : <button key={action.label} type="button" className="button primary" onClick={() => void openEdit(action.edit)}>{action.label}</button>)}
      </>}
    </PageHeader>
    {notice && <p className="notice" role="status">{notice}</p>}
    {!edit && <dl className="detail-grid detail-page">
      {(config.details ?? config.columns).map((column) => (
        <div key={column.key} className={typeof shown[column.key] === "object" && shown[column.key] !== null ? "wide" : undefined}>
          <dt>{column.label}</dt><dd>{column.render ? column.render(shown) : display(shown[column.key])}</dd>
        </div>
      ))}
    </dl>}
    {!edit && config.detailContent?.(shown, () => openDetail(shown))}
  </>;

  return <>
    {detailPage || <>
    <PageHeader title={screen.title}>
      {!config.single && <label className="view-picker button outline"><List />
        <Select aria-label="Tampilan daftar" value={compact ? "ringkas" : ""}
          onChange={(event) => update({ tampilan: event.target.value })}>
          <option value="">Daftar</option><option value="ringkas">Ringkas</option>
        </Select>
      </label>}
      <button className="button icon-button" aria-label="Segarkan" title="Segarkan" onClick={refresh}><RefreshCw /></button>
      {config.headerAction?.(exportQuery)}
      {config.exportEntity && <ExportButton entity={config.exportEntity} filters={exportQuery} />}
      {config.importKind && canImportKind(user, config.importKind) && <Link className="button outline" href={`/settings/import?kind=${config.importKind}`}>Impor</Link>}
      <details className="menu">
        <summary className="button icon-button" aria-label="Opsi halaman" title="Opsi halaman"><Ellipsis /></summary>
        <div className="popover">
          <button onClick={async (event) => {
            event.currentTarget.closest("details")?.removeAttribute("open");
            try { await navigator.clipboard.writeText(window.location.href); setNotice("Tautan disalin."); }
            catch { setNotice("Tautan gagal disalin. Salin alamat dari bilah peramban."); }
          }}>Salin tautan halaman</button>
        </div>
      </details>
      {createButton(true)}
    </PageHeader>
    {config.toolbar}
    {!config.single && <FilterBar filters={filters} values={filterValues}
      onChange={(key, value) => update({ [key]: value, offset: "" })} onClear={clear}
      sort={sort} onSort={(value) => update({ urut: value })} />}
    {notice && <p className="notice" role="status">{notice}</p>}
    {!current ? <EmptyState icon={screen.icon} title="Memuat data…" />
      : current.error ? <EmptyState icon={CircleAlert} title={denied ? "Akses ditolak" : "Data gagal dimuat"}
        description={current.error.message} action={!denied && <button className="button" onClick={refresh}>Coba lagi</button>} />
      : rows.length && config.renderRows ? config.renderRows(rows, (row) => void openDetail(row))
      : rows.length ? <DataTable rows={rows} columns={columns} title={screen.title} compact={compact}
        selectable={!config.exportEntity} selectedIds={picked} onSelectionChange={setPicked}
        bulkActions={!config.exportEntity && <button type="button" className="button" onClick={() => downloadCsv(screen.title, config.columns, rows.filter((row) => picked.includes(row.id)))}>Unduh CSV</button>}
        total={config.paged ? current.total : undefined} offset={config.paged ? offset : undefined} pageSize={config.paged ? pageSize : undefined}
        onPage={config.paged ? (next) => update({ offset: next ? String(next) : "" }, false) : undefined}
        onPageSizeChange={config.paged ? (size) => update({ per: String(size), offset: "" }, false) : undefined} />
      : <EmptyState icon={filtersActive ? SearchX : screen.icon} title={filtersActive ? "Tidak ada hasil" : `Belum ada ${config.item.toLocaleLowerCase("id")}`}
        description={filtersActive ? "Ubah atau hapus filter untuk melihat data lain." : offset ? "Kembali ke halaman pertama untuk melihat data." : screen.description}
        action={filtersActive ? <button className="button" onClick={clear}>Hapus filter</button>
          : offset ? <button className="button" onClick={() => update({ offset: "" }, false)}>Halaman pertama</button>
          : createButton(false)} />}
    </>}
    {edit && <DocumentForm key={shown?.id} page={!!shown} fullHref={edit.fullHref} title={edit.title} description={edit.description} renderErrorDetails={edit.renderErrorDetails} fields={edit.fields} submitLabel={edit.label}
      onClose={() => setEdit(undefined)} onReload={edit.versioned ? () => {
        setEdit(undefined);
        if (detail) void openDetail(detail);
        refresh();
      } : undefined}
      onSave={async (values) => {
        const body = JSON.stringify({ ...(edit.mapValues?.(values) ?? values), ...edit.extra });
        let key: string | undefined;
        if (edit.idempotent) {
          if (retry.current?.payload !== body) retry.current = { payload: body, key: crypto.randomUUID() };
          key = retry.current.key;
        }
        const result = await api<{ warnings?: { label: string }[] }>(edit.path, {
          method: edit.method ?? "POST", body, headers: key ? { "Idempotency-Key": key } : undefined,
        });
        setNotice(result.warnings?.length ? result.warnings.map((warning) => warning.label).join(" · ") : edit.successMessage ?? "Perubahan tersimpan.");
        setEdit(undefined);
        // tetap di halaman detail, muat ulang isinya
        if (detail) void openDetail(detail);
        refresh();
      }} />}
  </>;
}
