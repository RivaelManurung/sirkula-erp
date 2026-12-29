"use client";

import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { usePathname, useSearchParams } from "next/navigation";
import { displayCode } from "@/lib/display-labels";
import { displayDateValue } from "@/lib/business-date";
import { ListViewMenu } from "./list-view-menu";
import Link from "next/link";
import { CircleAlert, ChevronDown, Download, Ellipsis, MessageSquare, Plus, RefreshCw, SearchX } from "lucide-react";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { relatedReports, type Screen } from "@/lib/navigation";
import { DocumentForm, type Field } from "./document-form";
import { FilterBar, type Filter } from "./filter-bar";
import { PageHeader } from "./page-header";
import { StructuredValue } from "./structured-value";
import { DataTable, EmptyState, Status, displayedCellText, type Column } from "./table";
import { ExportButton } from "./export-button";
import { canImportKind, type ExportEntity } from "@/lib/data-transfer";
import { Select } from "@/components/select";
import { completeRows } from "@/lib/row-names";
import { workbook } from "@/lib/xlsx";
import { useSession } from "@/components/session";

import { ActionMenu, copyLink } from "./action-menu";
import { DetailCards } from "./detail-cards";
import { DetailLayout, rememberDetailList } from "./detail-layout";
import { AssignmentForm, TagForm } from "./document-context";
import { SavedViewsBar } from "./saved-views";
import { documentHref, entityForEndpoint } from "@/lib/document-links";
import { apiListRules, compareListValues, matchesListRules, operatorLabels, parseRules, serverListFields, type ListField } from "@/lib/list-filters";
import { formatDecimal } from "@/lib/decimal";
import { toast } from "@/lib/toast";
import { Toast } from "@/components/toast";

export type Row = { id: string; [key: string]: unknown };
export type Pair = { key: string; label: string; numeric?: boolean; nowrap?: boolean; render?: (row: Row) => ReactNode;
  /** Kelompok kotak di halaman rincian. */
  group?: string;
};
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
  /** Form buat baru: hanya ini yang punya "Buka form lengkap". */
  isNew?: boolean;
  /** Hanya untuk halaman ?new=1. */
  fullOnly?: boolean;
  fullHref?: string;
  dialogSize?: "default" | "wide" | "full";
  page?: boolean;
  mapValues?: (values: Record<string, unknown>) => Record<string, unknown>;
};
export type Action = { label: string; href: string; newTab?: boolean } | { label: string; edit: () => Edit | Promise<Edit> };
export type ListConfig = {
  endpoint: string;
  item: string;
  columns: Pair[];
  details?: Pair[];
  /** Peringatan di atas kotak rincian. */
  detailAlert?: (row: Row) => ReactNode;
  detailEndpoint?: (row: Row) => string;
  detailHref?: (row: Row) => string;
  wideDetail?: boolean;
  titleOf?: (row: Row) => string;
  linkableDetail?: boolean;
  filters?: Filter[];
  searchKeys?: string[];
  paged?: boolean;
  single?: boolean;
  /** Laporan: tabel berkotak dengan saringan per kolom, tanpa kotak pilih. */
  report?: boolean;
  hideColumnFilters?: boolean;
  read?: (result: unknown) => { rows: Row[]; total?: number };
  /** Lengkapi atau gabungkan baris dengan data yang tidak dikirim endpoint daftar. */
  enrich?: (rows: Row[]) => Promise<Row[]>;
  create?: (full?: boolean) => Edit | Promise<Edit>;
  createHref?: string;
  onCreate?: () => void;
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
  return displayDateValue(displayCode(String(value)));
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

function downloadCsv(title: string, columns: Pair[], rows: Row[]) {
  // Awalan kutip mencegah isi sel dibaca sebagai rumus oleh aplikasi lembar kerja.
  const cell = (value: unknown) => {
    const raw = typeof value === "object" || value == null ? "" : String(value);
    const safe = /^[=+\-@\t\r]/.test(raw) && !/^-?\d+(\.\d+)?$/.test(raw) ? `'${raw}` : raw;
    return `"${safe.replaceAll('"', '""')}"`;
  };
  columns = columns.filter((column) => !/(^id$|Id$)/.test(column.key) && (column.label !== "Aksi" || rows.some((row) => row[column.key] !== undefined)));
  const lines = [columns.map((column) => cell(column.label)), ...rows.map((row) => columns.map((column) => cell(column.render ? displayedCellText(column.render(row)) : display(row[column.key]))))];
  saveFile(`${title}.csv`, "\ufeff" + lines.map((line) => line.join(",")).join("\r\n"), "text/csv;charset=utf-8");
}
function saveFile(name: string, content: BlobPart, type: string) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([content], { type }));
  link.download = name;
  link.click();
  URL.revokeObjectURL(link.href);
}
function downloadExcel(title: string, columns: Pair[], rows: Row[], filters: [string, string][] = []) {
  const shown = columns.filter((column) => !/(^id$|Id$)/.test(column.key) && (column.label !== "Aksi" || rows.some((row) => row[column.key] !== undefined)));
  const value = (row: Row, column: Pair) => {
    const raw = str(row, column.key);
    if (/Date$|^date$|^(validUntil|effectiveFrom|effectiveTo)$/.test(column.key) && /^\d{4}-\d{2}-\d{2}$/.test(raw)) return raw;
    const label = column.render ? displayedCellText(column.render(row)) : "";
    if (column.numeric) return label === "—" ? "" : raw || label;
    if (label) return label;
    const text = raw;
    if (typeof row[column.key] === "boolean") return row[column.key] ? "Ya" : "Tidak";
    return column.key === "status" ? statusNames[text] ?? displayCode(text) : displayCode(text);
  };
  saveFile(`${title}.xlsx`, workbook(shown, rows.map((row) => shown.map((column) => value(row, column))), { title, filters }),
    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet");
}
const columnLabels: Record<string, string> = {
  brand: "Merek", barcode: "Barcode", email: "Email", phone: "Telepon", isCustomer: "Pelanggan", isSupplier: "Pemasok",
  isGroup: "Grup", active: "Aktif", createdAt: "Dibuat", updatedAt: "Diubah", grandTotal: "Total",
  docDate: "Tanggal dokumen", dueDate: "Jatuh tempo", type: "Jenis", itemType: "Jenis barang", rootType: "Tipe akun",
  status: "Status", docNumber: "Nomor dokumen", number: "Nomor dokumen", vendorBillNo: "Nomor tagihan",
};
const statusNames: Record<string, string> = { draft: "Draf", posted: "Diposting", cancelled: "Dibatalkan", approved: "Disetujui", pending_approval: "Menunggu persetujuan" };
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
      kind: /^(active|is[A-Z])/.test(key) ? "boolean" : /Date$|At$|^(validUntil|effectiveFrom|effectiveTo|startsOn|endsOn)$/.test(key) ? "date"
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
  const clearNotice = useCallback(() => setNotice(""), []);
  const [failure, setFailure] = useState("");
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
    setNotice(""); setFailure("");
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
      if (!controller.signal.aborted) setFailure((error as Error).message);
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
      // Tombol Back meninggalkan dokumen: form ubahnya ikut ditutup, bukan berubah jadi modal.
      setEdit(undefined);
    }
    // Memuat dokumen yang ditunjuk saat tautan berubah.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [linkedId]);

  async function openEdit(factory: () => Edit | Promise<Edit>) {
    if (opening.current) return;
    opening.current = true;
    setNotice(""); setFailure("");
    try {
      const next = await factory();
      retry.current = null;
      setEdit(next);
    } catch (error) {
      setFailure((error as Error).message);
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
  const wasCreatingFull = useRef(false);
  useEffect(() => {
    if (creatingFull && config.create) void openEdit(async () => ({ ...await config.create!(true), isNew: true, fullOnly: true }));
    else if (!creatingFull && wasCreatingFull.current) setEdit(undefined);
    wasCreatingFull.current = creatingFull;
  }, [creatingFull]);

  const create = config.create;
  const createButton = (primary: boolean) => {
    const style = `button ${primary ? "primary" : ""}`;
    const label = <><Plus /> {config.createLabel ?? `${primary ? "Tambah" : "Buat"} ${config.item.toLocaleLowerCase("id")}`}</>;
    const shortcut = primary ? {
      ref: (element: HTMLElement | null) => { newButton.current = element; },
      "aria-keyshortcuts": "Alt+N",
    } : {};
    if (config.createHref) return <Link className={style} href={config.createHref} {...shortcut}>{label}</Link>;
    if (config.onCreate) return <button className={style} {...shortcut} type="button" onClick={config.onCreate}>{label}</button>;
    return create && <button className={style} {...shortcut} onClick={() => void openEdit(async () => ({ ...await create(), isNew: true }))}>{label}</button>;
  };
  const columns: Column<Row>[] = config.columns.map((column, index) => ({
    ...column,
    render: (row) => {
      const value = column.render ? column.render(row) : /(^id$|Id$)/.test(column.key) ? "—" : column.numeric ? formatDecimal(str(row, column.key)) || "—" : display(row[column.key]);
      if (index !== 0) return value;
      const label = value === "—" && row.status === "draft" && /^(number|docNumber|docNo)$/.test(column.key) ? "Draf" : value;
      if (config.detailHref) return <Link className="cell-action" href={config.detailHref(row)} onClick={() => rememberDetailList(pathname, tableRows.map(config.detailHref!))}>{label}</Link>;
      return <button className="cell-action" onClick={() => showDetail(row)}>{label}</button>;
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
  const exportColumns = config.columns.filter((column) => visibleColumns.some((entry) => entry.key === column.key));
  async function exportExcel() {
    try {
      let all = rows;
      if (remotePage) {
        const whole = new URL(endpoint, window.location.origin);
        whole.searchParams.delete("limit");
        whole.searchParams.delete("offset");
        const result = await apiAll<Row>(whole.pathname + whole.search);
        const data = config.read ? config.read(result) : readData(result);
        all = await completeRows(config.enrich ? await config.enrich(data.rows) : data.rows, user.branches);
      }
      const shownValue = (value: string, options?: { value: string; label: string }[]) =>
        options?.find((option) => option.value === value)?.label ?? displayDateValue(value);
      downloadExcel(screen.title, exportColumns, all, [
        ...filters.filter((filter) => filterValues[filter.key]).map((filter): [string, string] => [filter.label, shownValue(filterValues[filter.key], filter.options)]),
        ...rules.map((rule): [string, string] => {
          const entry = listField(rule.field);
          const value = [rule.value, rule.valueTo].filter((part): part is string => !!part).map((part) => shownValue(part, entry.options)).join(" – ");
          return [entry.label, `${operatorLabels[rule.op]} ${value}`.trim()];
        }),
      ]);
    } catch (error) {
      setFailure((error as Error).message);
    }
  }
  const editPage = creatingFull || (!!shown && !!edit && (edit.page ?? edit.label === "Simpan"));
  const detailPage = shown && <DetailLayout key={shown.id} list={{ label: screen.title, href: pathname }} title={config.titleOf?.(shown) ?? (labelOf(shown) === "Rincian" ? shown.status === "draft" ? `Draf ${config.item.toLocaleLowerCase("id")}` : screen.title : labelOf(shown))}
    href={entity ? documentHref(entity, shown.id) ?? `${pathname}?document=${encodeURIComponent(shown.id)}` : undefined}
    onBack={config.single ? undefined : closeDetail} editing={editPage}
    identity={entity && !shown.id.startsWith("baris-") ? { entity: entity === "journal_entry" && shown.status === "draft" ? "journal_draft" : entity,
      id: shown.id, branchId: str(shown, "branchId"), updatedAt: str(shown, "updatedAt"), createdAt: str(shown, "createdAt") } : undefined}
    status={shown.status ? (config.columns.find((column) => column.key === "status")?.render?.(shown) ?? <Status tone={shown.status === "posted" ? "good" : shown.status === "cancelled" ? "bad" : undefined}>
      {statusNames[str(shown, "status")] ?? str(shown, "status")}</Status>) : typeof shown.active === "boolean"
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
    tabs={!editPage ? config.detailTabs?.(shown) : undefined}>
    <Toast message={notice} onShown={clearNotice} />
    {failure && <p className="form-message" role="alert">{failure}</p>}
    {!editPage && config.detailAlert?.(shown)}
    {!editPage && <DetailCards row={shown} columns={config.details ?? config.columns} />}
    {!editPage && config.detailContent?.(shown, () => openDetail(shown))}
  </DetailLayout>;

  return <>
    {(!editPage && detailPage) || (!editPage && <>
    <PageHeader title={screen.title}>
      {!config.single && <ListViewMenu reports={relatedReports(user, screen.path)} compact={compact} tree={!!config.renderRows}
        onChange={(value) => update({ tampilan: value ? "ringkas" : "" })} />}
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
        {(config.headerAction || importHref || config.exportEntity || tableRows.length > 0) && <div className="menu-group">
          <strong>Data</strong>
          {config.headerAction && <div data-keep-open>{config.headerAction(exportQuery)}</div>}
          {importHref && <Link href={importHref}>Impor</Link>}
          {config.exportEntity && <div data-keep-open><ExportButton entity={config.exportEntity} filters={exportQuery} advancedFilters={rules.length > 0} /></div>}
          {tableRows.length > 0 && <button type="button" onClick={() => void exportExcel()}>Unduh Excel</button>}
          {(canCsv || rules.length > 0) && tableRows.length > 0 && <button type="button" onClick={() => downloadCsv(screen.title, visibleColumns, tableRows)}>Unduh CSV halaman ini</button>}
        </div>}
        {has(user, "admin_settings:view") && <div className="menu-group"><strong>Akses</strong><Link href="/settings/users?bagian=peran">Pengguna &amp; peran</Link></div>}
        <button type="button" onClick={() => void copyLink(window.location.href).then(() => setNotice("Tautan disalin."), () => toast("Tautan gagal disalin.", "warn"))}>Salin tautan</button>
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
    <Toast message={notice} onShown={clearNotice} />
    {failure && !creatingFull && <p className="form-message" role="alert">{failure}</p>}
    {!current ? <EmptyState icon={screen.icon} title="Memuat data…" />
      : current.error ? <EmptyState icon={CircleAlert} title={denied ? "Akses ditolak" : "Data gagal dimuat"}
        description={current.error.message} action={!denied && <button className="button" onClick={refresh}>Coba lagi</button>} />
      : tableRows.length && useTree && config.renderRows ? config.renderRows(tableRows, showDetail)
      : tableRows.length ? <DataTable rows={tableRows} columns={[...visibleColumns, ...(hasMetadata ? [{
        key: "documentMeta", label: "Aktivitas", nowrap: true, render: (row: Row) => {
          const data = metadata?.[row.id];
          const updated = data?.updatedAt || str(row, "updatedAt");
          return <span className="inline-actions muted">{updated && <time dateTime={updated}>{ageLabel(updated)}</time>}
            {!!data?.commentCount && <span className="inline-actions" aria-label={`${data.commentCount} komentar`}><MessageSquare size={14} />{data.commentCount}</span>}</span>;
        },
      }] : [])]} title={screen.title} compact={compact}
        grid={config.report} hideColumnFilters={config.hideColumnFilters} selectable={!config.report} selectedIds={selectedIds} onSelectionChange={setPicked}
        bulkActions={<ActionMenu label="Aksi">
          <button type="button" onClick={() => downloadExcel(screen.title, exportColumns, pickedRows)}>Ekspor terpilih (Excel)</button>
          <button type="button" onClick={() => void navigator.clipboard.writeText(pickedRows.map(labelOf).join("\n"))
            .then(() => setNotice("Pilihan disalin."), () => toast("Pilihan gagal disalin.", "warn"))}>Salin nama atau nomor</button>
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
          : <>{createButton(false)}{importHref && <Link className="button outline" href={importHref}><Download /> Impor</Link>}</>} />}
    </>)}
    {entity && bulk === "tag" && <TagForm entity={entity} ids={selectedIds} onClose={() => setBulk(undefined)} onSaved={() => { setPicked([]); refresh(); }} />}
    {entity && bulk === "assign" && <AssignmentForm entity={entity} rows={pickedRows.map((row) => ({ id: row.id, branchId: str(row, "branchId") }))}
      onClose={() => setBulk(undefined)} onSaved={() => { setPicked([]); refresh(); }} />}
    {creatingFull && !edit && <PageHeader title={`${config.item} baru`}>
      <button type="button" className="button" onClick={() => update({ new: "", document: "" })}>Kembali</button>
      {failure && <button type="button" className="button" onClick={() => config.create && void openEdit(async () => ({ ...await config.create!(true), isNew: true }))}>Coba lagi</button>}
    </PageHeader>}
    {creatingFull && failure && <p role="alert" className="form-message">{failure}</p>}
    {/* Form lengkap tidak boleh sempat tampil sebagai modal setelah Back: modal itu akan mundur sekali lagi. */}
    {edit && !(edit.fullOnly && !creatingFull) && <DocumentForm key={`${shown?.id ?? "new"}:${creatingFull}:${edit.title}`} page={editPage} fullPage={creatingFull} pageList={{ label: screen.title, href: pathname }} size={edit.dialogSize} fullHref={!shown && !creatingFull ? edit.fullHref ?? (edit.isNew ? `${pathname}?new=1` : undefined) : undefined}
      title={edit.title} description={edit.description} renderErrorDetails={edit.renderErrorDetails} fields={edit.fields} submitLabel={edit.label}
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
        if (result.warnings?.length) toast(result.warnings.map((warning) => warning.label).join(" · "), "warn");
        else setNotice(edit.successMessage ?? "Perubahan tersimpan.");
        setEdit(undefined);
        if (creatingFull) update({ new: "" });
        // tetap di halaman detail, muat ulang isinya
        if (detail) void openDetail(detail);
        refresh();
      }} />}
  </>;
}
