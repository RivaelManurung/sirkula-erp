"use client";

import { useEffect, useRef, useState, type ReactNode } from "react";
import { usePathname, useSearchParams } from "next/navigation";
import Link from "next/link";
import { CircleAlert, ChevronDown, Ellipsis, List, MessageSquare, Plus, RefreshCw, SearchX } from "lucide-react";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { canAccessScreen, modules, type Screen } from "@/lib/navigation";
import { DocumentForm, type Field } from "./document-form";
import { FilterBar, type Filter } from "./filter-bar";
import { PageHeader } from "./page-header";
import { StructuredValue } from "./structured-value";
import { DataTable, EmptyState, Status, type Column } from "./table";
import { ExportButton } from "./export-button";
import { canImportKind, type ExportEntity } from "@/lib/data-transfer";
import { Select } from "@/components/select";
import { completeRows } from "@/lib/row-names";
import { useSession } from "@/components/session";

import { ActionMenu, copyLink } from "./action-menu";
import { DetailLayout, DetailSection, rememberDetailList } from "./detail-layout";
import { AssignmentForm, TagForm } from "./document-context";
import { SavedViewsBar } from "./saved-views";
import { documentHref, entityForEndpoint } from "@/lib/document-links";
import { apiListRules, compareListValues, matchesListRules, parseRules, serverListFields, type ListField } from "@/lib/list-filters";
import { formatDecimal } from "@/lib/decimal";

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
  create?: (full?: boolean) => Edit | Promise<Edit>;
  createHref?: string;
  createLabel?: string;
  createOptions?: { href: string; label: string }[];
  actions?: (row: Row) => Action[];
  headerAction?: (filters: URLSearchParams) => ReactNode;
  exportEntity?: ExportEntity;
  importKind?: string;
  importHref?: string;
  detailTabs?: (row: Row) => { label: string; content: ReactNode }[];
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
  return str(row, "name") || str(row, "docNumber") || str(row, "docNo") || str(row, "number") || str(row, "code") || str(row, "serialNo") || str(row, "batchNo") || str(row, "itemName") || str(row, "docType") || "Rincian";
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
    const raw = typeof value === "object" || value == null ? "" : String(value);
    const safe = /^[=+\-@\t\r]/.test(raw) && !/^-?\d+(\.\d+)?$/.test(raw) ? `'${raw}` : raw;
    return `"${safe.replaceAll('"', '""')}"`;
  };
  columns = columns.filter((column) => !/(^id$|Id$)/.test(column.key));
  const lines = [columns.map((column) => cell(column.label)), ...rows.map((row) => columns.map((column) => cell(row[column.key])))];
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob(["\ufeff" + lines.map((line) => line.join(",")).join("\r\n")], { type: "text/csv;charset=utf-8" }));
  link.download = `${title}.csv`;
  link.click();
  URL.revokeObjectURL(link.href);
}
const columnLabels: Record<string, string> = {
  brand: "Merek", barcode: "Barcode", email: "Email", phone: "Telepon", isCustomer: "Pelanggan", isSupplier: "Pemasok",
  isGroup: "Grup", active: "Aktif", createdAt: "Dibuat", updatedAt: "Diubah", grandTotal: "Total",
  docDate: "Tanggal dokumen", dueDate: "Jatuh tempo", type: "Jenis", itemType: "Jenis barang", rootType: "Tipe akun",
  status: "Status", docNumber: "Nomor dokumen", number: "Nomor dokumen", vendorBillNo: "Nomor tagihan",
};
const statusNames: Record<string, string> = { draft: "Draf", posted: "Terposting", cancelled: "Dibatalkan", approved: "Disetujui", pending_approval: "Menunggu persetujuan" };
type ListPreference = { hidden: string[]; quick: string[] };
type DocMeta = { commentCount: number; updatedAt?: string };
const age = new Intl.RelativeTimeFormat("id", { numeric: "auto" });

function ageLabel(value: string) {
  const minutes = Math.trunc((Date.parse(value) - Date.now()) / 60000);
  if (!Number.isFinite(minutes)) return "";
  if (Math.abs(minutes) < 60) return age.format(minutes, "minute");
  if (Math.abs(minutes) < 1440) return age.format(Math.trunc(minutes / 60), "hour");
  return age.format(Math.trunc(minutes / 1440), "day");
}

export function ResourceList({ screen, config }: { screen: Screen; config: ListConfig }) {
  const params = useSearchParams();
  const pathname = usePathname();
  const user = useSession();
  const entity = entityForEndpoint(config.endpoint);
  const preferencesKey = `sirkula:list:${user.id}:${pathname}:${config.endpoint}`;
  const [preferences, setPreferences] = useState<{ key: string; value: ListPreference }>();
  useEffect(() => {
    try {
      const raw = localStorage.getItem(preferencesKey);
      if (raw) {
        const value = JSON.parse(raw) as ListPreference;
        if (Array.isArray(value.hidden) && Array.isArray(value.quick)) setPreferences({ key: preferencesKey, value });
      }
    } catch { /* preferensi lokal opsional */ }
  }, [preferencesKey]);
  const prefs = preferences?.key === preferencesKey ? preferences.value : { hidden: [], quick: [] };
  function savePreferences(value: ListPreference) {
    setPreferences({ key: preferencesKey, value });
    try { localStorage.setItem(preferencesKey, JSON.stringify(value)); }
    catch { /* sesi masih dapat menggunakan pengaturannya */ }
  }
  const filters = config.filters ?? [];
  const filterValues = Object.fromEntries(filters.map((filter) => [filter.key, params.get(filter.key) ?? ""]));
  const server = serverListFields[config.endpoint.split("?")[0]];
  function listField(key: string): ListField {
    const column = [...config.columns, ...(config.details ?? [])].find((entry) => entry.key === key);
    const filter = filters.find((entry) => entry.key === key);
    return { key, label: columnLabels[key] ?? column?.label ?? filter?.label ?? key,
      options: filter?.options ?? (key === "status" ? Object.entries(statusNames).map(([value, label]) => ({ value, label })) : undefined),
      kind: /^(active|is[A-Z])/.test(key) ? "boolean" : /Date$|At$/.test(key) ? "date"
        : column?.numeric || key === "grandTotal" ? "number" : undefined };
  }
  const localKeys = config.columns.filter((entry) => !/Id$|^(id|action|lines|custom)$/.test(entry.key)
    && (!entry.render || entry.numeric || ["active", "status"].includes(entry.key))).map((entry) => entry.key);
  const filterFields = (server ? server.filter.split(" ").filter((key) => key !== "barcode" && (!key.endsWith("Id") || filters.some((filter) => filter.key === key && filter.options))) : localKeys).map(listField);
  const sortFields = (server ? server.sort.split(" ") : localKeys).map(listField);
  const rules = parseRules(params.get("filters"), filterFields);
  const filtersActive = Object.values(filterValues).some(Boolean) || rules.length > 0;
  const rawSort = params.get("sortBy") ?? "";
  const sortBy = sortFields.some((entry) => entry.key === rawSort) ? rawSort : "";
  const sort = params.get("sortDir") === "desc" || (!sortBy && params.get("urut") === "desc") ? "desc" : "asc";
  const legacySort = !sortBy && /^(asc|desc)$/.test(params.get("urut") ?? "");
  const localPage = config.paged && !server && !!(rules.length || sortBy || legacySort);
  const remotePage = config.paged && !localPage;
  const compact = params.get("tampilan") === "ringkas";
  const rawOffset = params.get("offset") ?? "";
  const pageSize = pageSizes.find((size) => String(size) === params.get("per")) ?? pageSizes[0];
  const [picked, setPicked] = useState<string[]>([]);
  const offset = /^\d{1,8}$/.test(rawOffset) ? Math.floor(parseInt(rawOffset, 10) / pageSize) * pageSize : 0;
  const query = new URLSearchParams();
  for (const filter of filters) {
    const value = filterValues[filter.key].trim();
    if (value && (config.paged || filter.server)) query.set(filter.key, value);
  }
  if (server && rules.length) query.set("filters", JSON.stringify(apiListRules(rules)));
  if (server && sortBy) {
    query.set("sortBy", sortBy);
    query.set("sortDir", sort);
  }
  if (remotePage) {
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
  const [bulk, setBulk] = useState<"tag" | "assign">();
  const [meta, setMeta] = useState<{ endpoint: string; revision: number; data: Record<string, DocMeta> }>();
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
        const whole = !remotePage && !current.single && !current.read;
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
  }, [endpoint, revision, config.paged, remotePage]);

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
    update({ ...Object.fromEntries(filters.map((filter) => [filter.key, ""])), offset: "", filters: "" });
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

  const linkedId = !config.detailHref && !config.single && (config.linkableDetail || entity) ? params.get("document") : null;
  const linkDetail = !config.detailHref && !config.single && !!(config.linkableDetail || entity);
  function showDetail(row: Row) {
    if (linkDetail) update({ document: row.id }, false);
    else void openDetail(row);
  }
  function closeDetail() {
    pendingDetail.current?.abort();
    setDetail(undefined);
    if (linkedId) update({ document: "" }, false);
  }
  useEffect(() => {
    if (linkedId && config.detailEndpoint) void openDetail({ id: linkedId });
    if (!linkedId && linkDetail) {
      pendingDetail.current?.abort();
      setDetail(undefined);
    }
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
    if (!server && !matchesListRules(row, rules, filterFields)) return false;
    if (config.paged) return true;
    return filters.every((filter) => {
      if (filter.server) return true;
      const value = filterValues[filter.key].trim().toLocaleLowerCase("id");
      if (!value) return true;
      const target = filter.key === "q" ? (config.searchKeys ?? ["name", "code"]).map((key) => str(row, key)).join(" ") : String(row[filter.key] ?? "");
      return filter.options ? target.toLocaleLowerCase("id") === value : target.toLocaleLowerCase("id").includes(value);
    });
  });
  if ((!server && sortBy) || legacySort) {
    rows.sort((first, second) => (sortBy
      ? compareListValues(first[sortBy], second[sortBy], listField(sortBy).kind)
      : compareListValues(labelOf(first), labelOf(second))) * (sort === "asc" ? 1 : -1));
  }
  const useTree = !!config.renderRows && !compact && !sortBy;
  const browserPage = !remotePage && !useTree && !config.single;
  const browserOffset = Math.min(offset, Math.max(0, Math.ceil(rows.length / pageSize) - 1) * pageSize);
  const tableRows = browserPage ? rows.slice(browserOffset, browserOffset + pageSize) : rows;
  const pickedRows = tableRows.filter((row) => picked.includes(row.id));
  const selectedIds = pickedRows.map((row) => row.id);
  const rowData = tableRows;
  const metaIds = entity && !config.single && !useTree ? rowData.filter((row) => !row.id.startsWith("baris-")).map((row) => row.id) : [];
  const metaKey = metaIds.join(",");
  useEffect(() => {
    if (!entity || !metaKey) return;
    const controller = new AbortController();
    const ids = metaKey.split(",");
    const batches = Array.from({ length: Math.ceil(ids.length / 200) }, (_, index) => ids.slice(index * 200, (index + 1) * 200));
    Promise.allSettled(batches.map((batch) => api<{ data: Record<string, DocMeta> }>("/doc-meta", {
      method: "POST", body: JSON.stringify({ entity, ids: batch }), signal: controller.signal,
    }))).then((results) => {
      if (!controller.signal.aborted) setMeta({ endpoint, revision, data: Object.assign({}, ...results.flatMap((result) => result.status === "fulfilled" ? [result.value.data] : [])) });
    });
    return () => controller.abort();
  }, [entity, endpoint, revision, metaKey]);
  const metadata = meta?.endpoint === endpoint && meta.revision === revision ? meta.data : undefined;
  const hasMetadata = tableRows.some((row) => metadata?.[row.id] || row.updatedAt);
  const creatingFull = params.get("new") === "1" && !!config.create && !config.createHref;
  useEffect(() => {
    if (creatingFull && config.create) void openEdit(() => config.create!(true));
  }, [creatingFull]);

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
      const value = column.render ? column.render(row) : /(^id$|Id$)/.test(column.key) ? "—" : column.numeric ? formatDecimal(str(row, column.key)) || "—" : display(row[column.key]);
      if (index !== 0) return value;
      if (config.detailHref) return <Link className="cell-action" href={config.detailHref(row)} onClick={() => rememberDetailList(pathname, tableRows.map(config.detailHref!))}>{value}</Link>;
      return <button className="cell-action" onClick={() => showDetail(row)}>{value}</button>;
    },
  }));
  const denied = current?.error instanceof ApiError && current.error.status === 403;

  const shown = config.single ? rows[0] : config.detailEndpoint ? (linkedId && detail?.id !== linkedId ? undefined : detail)
    : rows.find((row) => row.id === (linkedId || detail?.id)) ?? detail;
  const position = shown ? rows.findIndex((row) => row.id === shown.id) : -1;
  const detailActions = shown ? config.actions?.(shown) ?? [] : [];
  const primaryAction = detailActions.find((action) => /^(Ubah|Posting|Simpan|Setujui)/.test(action.label));
  const renderAction = (action: Action) => "href" in action
    ? <a key={action.label} className="button outline" href={action.href} target={action.newTab ? "_blank" : undefined}
      rel={action.newTab ? "noopener noreferrer" : undefined}>{action.label}</a>
    : <button key={action.label} type="button" className={action === primaryAction ? "button primary" : "button"}
      onClick={() => void openEdit(action.edit)}>{action.label}</button>;
  const importHref = config.importKind && canImportKind(user, config.importKind)
    ? config.importHref ?? `/settings/import?kind=${config.importKind}` : undefined;
  const canCsv = !config.exportEntity;
  const visibleColumns = columns.filter((column, index) => index === 0 || !prefs.hidden.includes(column.key));
  const visibleFilters = filters;
  const report = ({ "/sales/orders": "/sales/reports", "/sales/invoices": "/sales/reports",
    "/purchasing/orders": "/purchasing/reports", "/inventory/items": "/inventory/stock-reports" } as Record<string, string>)[screen.path];
  const reportScreen = modules.flatMap((module) => module.screens).find((entry) => entry.path === report && canAccessScreen(user, entry));
  const detailPage = shown && <DetailLayout key={shown.id} list={{ label: screen.title, href: pathname }} title={labelOf(shown)}
    href={entity ? documentHref(entity, shown.id) ?? `${pathname}?document=${encodeURIComponent(shown.id)}` : undefined}
    onBack={config.single ? undefined : closeDetail} editing={!!edit}
    identity={entity && !shown.id.startsWith("baris-") ? { entity: entity === "journal_entry" && shown.status === "draft" ? "journal_draft" : entity,
      id: shown.id, branchId: str(shown, "branchId"), updatedAt: str(shown, "updatedAt"), createdAt: str(shown, "createdAt") } : undefined}
    status={shown.status ? <Status tone={shown.status === "posted" ? "good" : shown.status === "cancelled" ? "bad" : undefined}>
      {statusNames[str(shown, "status")] ?? str(shown, "status")}</Status> : typeof shown.active === "boolean"
      ? <Status tone={shown.active ? "good" : undefined}>{shown.active ? "Aktif" : "Nonaktif"}</Status> : undefined}
    actions={!edit && detailActions.filter((action) => action !== primaryAction && !/^Cetak/.test(action.label)).map(renderAction)}
    primary={!edit && primaryAction && renderAction(primaryAction)}
    print={!edit && detailActions.filter((action) => /^Cetak/.test(action.label)).map(renderAction)}
    reports={entity === "account" && has(user, ["accounting:view", "financial_reports:view"]) && !shown.isGroup
      ? <Link href={`/finance/general-ledger?accountId=${encodeURIComponent(shown.id)}`}>Buku besar</Link>
      : entity === "warehouse" && has(user, "inventory:view") ? <Link href={`/inventory/stock-card?warehouseId=${encodeURIComponent(shown.id)}`}>Kartu stok</Link> : undefined}
    reload={() => { if (config.detailEndpoint) void openDetail(shown); refresh(); }}
    createHref={config.createHref ?? (config.create ? `${pathname}?new=1` : undefined)}
    previous={!edit && position > 0 ? () => showDetail(rows[position - 1]) : undefined}
    next={!edit && position >= 0 && position < rows.length - 1 ? () => showDetail(rows[position + 1]) : undefined}
    tabs={!edit ? config.detailTabs?.(shown) : undefined}>
    {notice && <p className="notice" role="status">{notice}</p>}
    {!edit && <DetailSection title="Informasi utama">
      <dl className="detail-grid detail-page">
        {(config.details ?? config.columns).map((column) => <div key={column.key} className={typeof shown[column.key] === "object" && shown[column.key] !== null ? "wide" : undefined}>
          <dt>{column.label}</dt><dd>{column.render ? column.render(shown) : /(^id$|Id$)/.test(column.key) ? "—" : display(shown[column.key])}</dd>
        </div>)}
      </dl>
    </DetailSection>}
    {!edit && config.detailContent?.(shown, () => openDetail(shown))}
  </DetailLayout>;

  return <>
    {(!creatingFull && detailPage) || (!creatingFull && <>
    <PageHeader title={screen.title}>
      {!config.single && <label className="view-picker button outline"><List />
        <Select aria-label="Tampilan daftar" value={compact ? "ringkas" : ""}
          onChange={(event) => { if (event.target.value === "report" && reportScreen) window.location.assign(reportScreen.path); else update({ tampilan: event.target.value }); }}>
          <option value="">Daftar</option><option value="ringkas">Ringkas</option>
          {reportScreen && <option value="report">Laporan</option>}
        </Select>
      </label>}
      <button className="button icon-button" aria-label="Segarkan" title="Segarkan" onClick={refresh}><RefreshCw /></button>
      <ActionMenu label="Opsi halaman" icon={<Ellipsis />}>
        <div className="menu-group" data-keep-open>
          <strong>Tampilan</strong>
          <details><summary>Atur kolom</summary>{config.columns.slice(1).map((column) => <label key={column.key}>
            <input type="checkbox" checked={!prefs.hidden.includes(column.key)} onChange={(event) => savePreferences({
              ...prefs, hidden: event.target.checked ? prefs.hidden.filter((key) => key !== column.key) : [...prefs.hidden, column.key],
            })} />{column.label}
          </label>)}</details>
          {!!filters.length && <details><summary>Atur filter cepat</summary>{filters.filter((filter) => !filter.hidden).map((filter) => <label key={filter.key}>
            <input type="checkbox" checked={prefs.quick.includes(filter.key) !== !!filter.advanced} onChange={() => savePreferences({
              ...prefs, quick: prefs.quick.includes(filter.key) ? prefs.quick.filter((key) => key !== filter.key) : [...prefs.quick, filter.key],
            })} />{filter.label}
          </label>)}</details>}
          {entity && <details><summary>Tampilan tersimpan</summary>
            <SavedViewsBar entity={entity} currentFilters={{ ...filterValues, filters: rules }} columns={visibleColumns.map((column) => column.key)}
              sortBy={sortBy} sortDir={sort} onApply={(view) => {
                const values = Object.fromEntries(filters.map((filter) => [filter.key, typeof view.filters?.[filter.key] === "string" ? view.filters[filter.key] as string : ""]));
                update({ ...values, filters: JSON.stringify(view.filters?.filters ?? []), sortBy: view.sortBy ?? "", sortDir: view.sortDir ?? "", offset: "" });
                if (view.columns?.length) savePreferences({ ...prefs, hidden: columns.filter((column) => !view.columns?.includes(column.key)).map((column) => column.key) });
              }} />
          </details>}
        </div>
        {(config.headerAction || importHref || config.exportEntity || (canCsv && tableRows.length > 0)) && <div className="menu-group">
          <strong>Data</strong>
          {config.headerAction && <div data-keep-open>{config.headerAction(exportQuery)}</div>}
          {importHref && <Link href={importHref}>Impor</Link>}
          {config.exportEntity && <div data-keep-open><ExportButton entity={config.exportEntity} filters={exportQuery} advancedFilters={rules.length > 0} /></div>}
          {(canCsv || rules.length > 0) && tableRows.length > 0 && <button type="button" onClick={() => downloadCsv(screen.title, visibleColumns, tableRows)}>Unduh CSV halaman ini</button>}
        </div>}
        {has(user, "admin_settings:view") && <div className="menu-group"><strong>Akses</strong><Link href="/settings/users?bagian=peran">Pengguna &amp; peran</Link></div>}
        <button type="button" onClick={() => void copyLink(window.location.href).then(() => setNotice("Tautan disalin."), () => setNotice("Tautan gagal disalin."))}>Salin tautan</button>
      </ActionMenu>
      <div className="inline-actions create-split">{createButton(true)}
        {(config.create || config.createHref) && (importHref || !!config.createOptions?.length) && <ActionMenu label="Aksi buat lainnya" icon={<ChevronDown />}>
          {importHref && <Link href={importHref}>Impor</Link>}
          {config.createOptions?.map((option) => <Link key={option.href} href={option.href}>{option.label}</Link>)}
        </ActionMenu>}
      </div>
    </PageHeader>
    {config.toolbar}
    {!config.single && <FilterBar filters={visibleFilters.map((filter) => ({ ...filter, advanced: !!filter.advanced !== prefs.quick.includes(filter.key) }))} values={filterValues}
      onChange={(key, value) => update({ [key]: value, offset: "" })} onClear={clear}
      rules={rules} ruleFields={filterFields} onRules={(value) => update({ filters: value.length ? JSON.stringify(value) : "", offset: "" })}
      sort={sort} sortBy={sortBy} sortFields={sortFields} onColumnSort={(field, dir) => update({ sortBy: field, sortDir: field ? dir : "", urut: "", offset: "" })} />}
    {notice && <p className="notice" role="status">{notice}</p>}
    {!current ? <EmptyState icon={screen.icon} title="Memuat data…" />
      : current.error ? <EmptyState icon={CircleAlert} title={denied ? "Akses ditolak" : "Data gagal dimuat"}
        description={current.error.message} action={!denied && <button className="button" onClick={refresh}>Coba lagi</button>} />
      : tableRows.length && useTree && config.renderRows ? config.renderRows(tableRows, showDetail)
      : tableRows.length ? <DataTable rows={tableRows} columns={[...visibleColumns, ...(hasMetadata ? [{
        key: "documentMeta", label: "Aktivitas", render: (row: Row) => {
          const data = metadata?.[row.id];
          const updated = data?.updatedAt || str(row, "updatedAt");
          return <span className="inline-actions muted">{updated && <time dateTime={updated}>{ageLabel(updated)}</time>}
            {!!data?.commentCount && <span className="inline-actions" aria-label={`${data.commentCount} komentar`}><MessageSquare size={14} />{data.commentCount}</span>}</span>;
        },
      }] : [])]} title={screen.title} compact={compact}
        selectable selectedIds={selectedIds} onSelectionChange={setPicked}
        bulkActions={<ActionMenu label="Aksi">
          <button type="button" onClick={() => downloadCsv(screen.title, visibleColumns, pickedRows)}>Ekspor terpilih</button>
          <button type="button" onClick={() => void navigator.clipboard.writeText(pickedRows.map(labelOf).join("\n"))
            .then(() => setNotice("Pilihan disalin."), () => setNotice("Pilihan gagal disalin."))}>Salin nama atau nomor</button>
          {entity && pickedRows.every((row) => metadata?.[row.id]) && <button type="button" onClick={() => setBulk("tag")}>Tambah tag</button>}
          {entity && has(user, "admin_settings:view") && pickedRows.every((row) => row.branchId && metadata?.[row.id]) && <button type="button" onClick={() => setBulk("assign")}>Tugaskan</button>}
          {pickedRows.length === 1 && config.actions?.(pickedRows[0]).filter((action) => /^(Cetak|Nonaktifkan|Hapus)/.test(action.label)).map(renderAction)}
        </ActionMenu>}
        total={remotePage ? current.total : rows.length} offset={remotePage ? offset : browserOffset} pageSize={pageSize}
        onPage={remotePage || browserPage ? (next) => { setPicked([]); update({ offset: next ? String(next) : "" }, false); } : undefined}
        onPageSizeChange={remotePage || browserPage ? (size) => { setPicked([]); update({ per: String(size), offset: "" }, false); } : undefined} />
      : <EmptyState icon={filtersActive ? SearchX : screen.icon} title={filtersActive ? "Tidak ada hasil" : `Belum ada ${config.item.toLocaleLowerCase("id")}`}
        description={filtersActive ? "Ubah atau hapus filter untuk melihat data lain." : offset ? "Kembali ke halaman pertama untuk melihat data." : screen.description}
        action={filtersActive ? <button className="button" onClick={clear}>Hapus filter</button>
          : offset ? <button className="button" onClick={() => update({ offset: "" }, false)}>Halaman pertama</button>
          : createButton(false)} />}
    </>)}
    {entity && bulk === "tag" && <TagForm entity={entity} ids={selectedIds} onClose={() => setBulk(undefined)} onSaved={() => { setPicked([]); refresh(); }} />}
    {entity && bulk === "assign" && <AssignmentForm entity={entity} rows={pickedRows.map((row) => ({ id: row.id, branchId: str(row, "branchId") }))}
      onClose={() => setBulk(undefined)} onSaved={() => { setPicked([]); refresh(); }} />}
    {creatingFull && !edit && <PageHeader title={`${screen.title} / ${config.item} baru`}>
      <button type="button" className="button" onClick={() => update({ new: "", document: "" })}>Kembali</button>
      {notice && <button type="button" className="button" onClick={() => config.create && void openEdit(() => config.create!(true))}>Coba lagi</button>}
    </PageHeader>}
    {creatingFull && notice && <p role="alert" className="notice">{notice}</p>}
    {edit && <DocumentForm key={`${shown?.id ?? "new"}:${creatingFull}:${edit.title}`} page={!!shown || creatingFull} fullHref={!shown && !creatingFull ? edit.fullHref ?? `${pathname}?new=1` : undefined}
      title={creatingFull ? `${screen.title} / ${config.item} baru` : edit.title} description={edit.description} renderErrorDetails={edit.renderErrorDetails} fields={edit.fields} submitLabel={edit.label}
      onClose={() => { setEdit(undefined); if (creatingFull) update({ new: "" }); }} onReload={edit.versioned ? () => {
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
        if (creatingFull) update({ new: "" });
        // tetap di halaman detail, muat ulang isinya
        if (detail) void openDetail(detail);
        refresh();
      }} />}
  </>;
}
