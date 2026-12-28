"use client";

import { displayDateValue } from "@/lib/business-date";
import { Dialog } from "@/components/dialog";
import Link from "next/link";
import { Children, useEffect, useRef, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronLeft, ChevronRight, type LucideIcon } from "lucide-react";
import { Select } from "@/components/select";
import { formatDecimal, sumDecimals } from "@/lib/decimal";

export type Column<T> = {
  key: string;
  label: string;
  numeric?: boolean;
  nowrap?: boolean;
  sortable?: boolean;
  /** Jumlahkan kolom ini di baris Total (hanya untuk tabel yang datanya sudah lengkap). */
  sum?: boolean;
  render: (row: T) => ReactNode;
  /** Hanya tampil di halaman rincian, tidak di tabel. */
  detailOnly?: boolean;
};

/** Nama baris untuk judul rincian; ID database tidak pernah dipakai. */
function tableValue(value: ReactNode) {
  return typeof value === "string" ? displayDateValue(value) : value;
}

/** Teks yang dicari saringan kolom: nilai asli, tanggal tampilan, angka berformat, dan teks yang dirender. */
function searchText<T>(row: T, column: Column<T>) {
  const raw = (row as Record<string, unknown>)[column.key];
  const rendered = column.render(row);
  const parts = typeof rendered === "string" || typeof rendered === "number" ? [String(tableValue(String(rendered)))] : [];
  if (typeof raw === "string" || typeof raw === "number") {
    parts.push(String(raw), displayDateValue(String(raw)));
    if (column.numeric) parts.push(formatDecimal(String(raw)));
  }
  return parts.join(" ").toLocaleLowerCase("id");
}

function rowName(row: object) {
  const data = row as Record<string, unknown>;
  for (const key of ["name", "number", "docNumber", "targetDocNumber", "docNo", "code", "accountName", "itemName"]) {
    if (typeof data[key] === "string" && data[key]) return data[key] as string;
  }
  return "Rincian";
}

export function EmptyState({ title, description, action }: {
  icon: LucideIcon; title: string; description?: string; action?: ReactNode;
}) {
  return <section className="empty" aria-live="polite"><div>
    <svg className="empty-illustration" viewBox="0 0 64 40" fill="none" aria-hidden="true">
      <path d="M12 29h40M15 26v-9h34v9M19 17l4-8h18l4 8M24 22h16" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M7 14h6M10 11v6m44-9h5m-2.5-2.5v5" stroke="currentColor" opacity=".5" strokeLinecap="round" />
    </svg>
    <h2>{title}</h2>
    {description && <p>{description}</p>}
    {action && <div className="empty-actions">{action}</div>}
  </div></section>;
}

export function DataTable<T extends { id: string }>({
  columns,
  rows,
  title,
  compact,
  paginate = true,
  offset,
  total,
  pageSize,
  pageSizes = [20, 100, 200],
  onPage,
  onPageSizeChange,
  sortKey,
  sortDir,
  onSortChange,
  selectable = false,
  selectedIds,
  onSelectionChange,
  bulkActions,
  detailHref,
  grid = false,
}: {
  columns: Column<T>[];
  rows: T[];
  title: string;
  compact?: boolean;
  paginate?: boolean;
  offset?: number;
  total?: number;
  pageSize?: number;
  pageSizes?: number[];
  onPage?: (offset: number) => void;
  onPageSizeChange?: (size: number) => void;
  sortKey?: string;
  sortDir?: "asc" | "desc" | "";
  onSortChange?: (key: string, dir: "asc" | "desc") => void;
  selectable?: boolean;
  selectedIds?: string[];
  onSelectionChange?: (ids: string[]) => void;
  bulkActions?: ReactNode;
  detailHref?: (row: T) => string | undefined;
  /** Tampilan laporan: garis kotak, nomor baris, dan saringan di tiap kolom. */
  grid?: boolean;
}) {
  const selectAllRef = useRef<HTMLInputElement>(null);
  // Klik baris: pakai tautan/tombol di sel pertama bila ada, selain itu tampilkan rincian baris ini.
  const [openedId, setOpenedId] = useState<string>();
  // Tanpa onPage (data sudah lengkap di klien), tabel memecah halaman sendiri.
  const [localOffset, setLocalOffset] = useState(0);
  const [localSize, setLocalSize] = useState(pageSizes[0]);
  const local = !onPage;
  const [columnFilters, setColumnFilters] = useState<Record<string, string>>({});
  const needles = grid ? Object.entries(columnFilters).filter(([, value]) => value.trim()) : [];
  if (needles.length) {
    rows = rows.filter((row) => needles.every(([key, value]) => {
      const column = columns.find((entry) => entry.key === key);
      return !column || searchText(row, column).includes(value.trim().toLocaleLowerCase("id"));
    }));
  }
  const allRows = rows;
  const totals = local && allRows.length > 0 && columns.some((column) => column.sum);
  if (local && paginate) {
    total = rows.length;
    pageSize = localSize;
    offset = Math.min(localOffset, Math.max(0, Math.ceil(total / localSize) - 1) * localSize);
    onPage = setLocalOffset;
    onPageSizeChange = (size) => { setLocalSize(size); setLocalOffset(0); };
    rows = rows.slice(offset, offset + localSize);
  }
  const selected = new Set(selectedIds ?? []);
  const allSelected = selectable && rows.length > 0 && rows.every((row) => selected.has(row.id));
  const someSelected = selectable && rows.some((row) => selected.has(row.id)) && !allSelected;

  useEffect(() => {
    if (selectAllRef.current) selectAllRef.current.indeterminate = someSelected;
  }, [someSelected]);

  const opened = allRows.find((row) => row.id === openedId);

  function openRow(row: T, event: { target: EventTarget; currentTarget: HTMLTableRowElement }) {
    const target = event.target as HTMLElement;
    if (target.closest("a, button, input, label, select, textarea, summary, dialog, [role=option]")) return;
    if (window.getSelection()?.toString()) return;
    const action = event.currentTarget.querySelector<HTMLElement>(".cell-action");
    if (action) action.click();
    else if (!totals) setOpenedId(row.id);
  }

  function toggleAll() {
    if (!onSelectionChange) return;
    if (allSelected) {
      const pageIds = new Set(rows.map((row) => row.id));
      onSelectionChange((selectedIds ?? []).filter((id) => !pageIds.has(id)));
    } else {
      const next = new Set(selectedIds ?? []);
      for (const row of rows) next.add(row.id);
      onSelectionChange(Array.from(next));
    }
  }

  function toggleRow(id: string) {
    if (!onSelectionChange) return;
    const next = new Set(selectedIds ?? []);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    onSelectionChange(Array.from(next));
  }

  function handleSort(columnKey: string) {
    if (!onSortChange) return;
    const nextDir: "asc" | "desc" = sortKey === columnKey && sortDir === "asc" ? "desc" : "asc";
    onSortChange(columnKey, nextDir);
  }

  // Rincian tampil sebagai dialog; tombol aksi ada di bagian bawahnya.
  const isAction = (column: Column<T>) => column.label === "Aksi";
  const shownColumns = columns.filter((column) => !column.detailOnly && (!isAction(column) || rows.some((row) => Children.toArray(column.render(row)).length > 0)));
  const cellClass = (column: Column<T>) => [column.numeric && "numeric", column.nowrap && "cell-nowrap"].filter(Boolean).join(" ") || undefined;

  return <>
    {opened && <Dialog className="row-dialog" title={rowName(opened)} onClose={() => setOpenedId(undefined)} closeOnBackdrop>
      <details className="detail-section" open><summary>Informasi baris</summary><dl className="detail-grid">
        {columns.filter((column) => !isAction(column)).map((column) => <div key={column.key}><dt>{column.label}</dt><dd>{tableValue(column.render(opened))}</dd></div>)}
      </dl></details>
      {(shownColumns.some(isAction) || detailHref?.(opened)) && <footer className="form-footer" onClick={(event) => { if (event.target instanceof Element && event.target.closest("a, button")) setOpenedId(undefined); }}>
        {detailHref?.(opened) && <Link className="button form-full-link" href={detailHref(opened)!}>Buka form lengkap</Link>}
        {shownColumns.filter(isAction).map((column) => <span key={column.key} className="inline-actions">{column.render(opened)}</span>)}
      </footer>}
    </Dialog>}
    {selectable && selected.size > 0 && (
      <div className="bulk-bar" role="region" aria-label="Aksi massal">
        <span><strong>{selected.size}</strong> dipilih</span>
        <div className="inline-actions">
          {bulkActions}
          <button type="button" className="button" onClick={() => onSelectionChange?.([])}>Batal pilih</button>
        </div>
      </div>
    )}
    <div className={["table-region", compact && "compact", grid && "grid-report"].filter(Boolean).join(" ")} tabIndex={0} role="region" aria-label={title}>
      <table aria-label={title}>
        <thead>
          <tr>
            {selectable && (
              <th scope="col" className="col-check">
                <input
                  ref={selectAllRef}
                  type="checkbox"
                  aria-label="Pilih semua baris di halaman ini"
                  checked={allSelected}
                  onChange={toggleAll}
                />
              </th>
            )}
            {grid && <th scope="col" className="col-number" aria-label="Nomor baris" />}
            {shownColumns.map((column) => {
              const isSorted = sortKey === column.key && (sortDir === "asc" || sortDir === "desc");
              const ariaSort = column.sortable && onSortChange
                ? (isSorted ? (sortDir === "asc" ? "ascending" : "descending") : "none")
                : undefined;
              return (
                <th
                  scope="col"
                  key={column.key}
                  className={cellClass(column)}
                  aria-sort={ariaSort}
                >
                  {column.sortable && onSortChange ? (
                    <button
                      type="button"
                      className={`sort-header ${column.numeric ? "numeric" : ""}`}
                      onClick={() => handleSort(column.key)}
                    >
                      <span>{column.label}</span>
                      {isSorted ? (sortDir === "asc" ? <ArrowUp aria-hidden="true" /> : <ArrowDown aria-hidden="true" />) : <ArrowUpDown aria-hidden="true" className="sort-idle" />}
                    </button>
                  ) : column.label}
                </th>
              );
            })}
          </tr>
          {grid && <tr className="filter-row">
            {selectable && <th />}
            <th className="col-number" />
            {shownColumns.map((column) => <th key={column.key} className={cellClass(column)}>
              {column.label !== "Aksi" && <input type="search" value={columnFilters[column.key] ?? ""}
                aria-label={`Saring ${column.label}${local ? "" : " di halaman ini"}`} title={local ? undefined : "Menyaring baris di halaman ini saja"}
                onChange={(event) => { setColumnFilters({ ...columnFilters, [column.key]: event.target.value }); setLocalOffset(0); }} />}
            </th>)}
          </tr>}
        </thead>
        <tbody>
          {!rows.length && <tr><td className="muted" colSpan={Math.max(1, shownColumns.length + (selectable ? 1 : 0) + (grid ? 1 : 0))}>{needles.length ? "Tidak ada baris yang cocok" : "Belum ada data"}</td></tr>}
          {rows.map((row, index) => (
            <tr key={row.id} className={selectable && selected.has(row.id) ? "row-selected clickable" : "clickable"} tabIndex={0}
              onClick={(event) => openRow(row, event)}
              onKeyDown={(event) => { if (event.key === "Enter" && event.target === event.currentTarget) openRow(row, event); }}>
              {selectable && (
                <td className="col-check">
                  <input
                    type="checkbox"
                    aria-label={`Pilih baris ${index + 1}`}
                    checked={selected.has(row.id)}
                    onChange={() => toggleRow(row.id)}
                  />
                </td>
              )}
              {grid && <td className="col-number">{(offset ?? 0) + index + 1}</td>}
              {shownColumns.map((column) => (
                <td key={column.key} className={cellClass(column)}>
                  {tableValue(column.render(row))}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
        {totals && <tfoot>
          <tr>
            {selectable && <td />}
            {grid && <td />}
            {shownColumns.map((column, index) => (
              <td key={column.key} className={cellClass(column)}>
                {column.sum ? formatDecimal(sumDecimals(allRows.map((row) => String((row as Record<string, unknown>)[column.key] ?? "0"))))
                  : index === 0 ? (needles.length ? "Total tersaring" : "Total") : ""}
              </td>
            ))}
          </tr>
        </tfoot>}
      </table>
    </div>
    {paginate && offset !== undefined && total !== undefined && total > 0 && pageSize && onPage && (
      <nav className="pagination" aria-label="Halaman daftar">
        {onPageSizeChange && (
          <div className="segmented" role="group" aria-label="Baris per halaman">
            {pageSizes.map((size) => (
              <button key={size} type="button" aria-pressed={size === pageSize} onClick={() => onPageSizeChange(size)}>{size}</button>
            ))}
          </div>
        )}
        <span>{rows.length ? `${offset + 1}–${offset + rows.length} dari ${total}` : `0 dari ${total}`}</span>
        <button className="button icon-button" aria-label="Halaman sebelumnya" disabled={offset === 0}
          onClick={() => onPage(Math.max(0, offset - pageSize))}><ChevronLeft /></button>
        <button className="button icon-button" aria-label="Halaman berikutnya" disabled={offset + pageSize >= total}
          onClick={() => onPage(offset + pageSize)}><ChevronRight /></button>
      </nav>
    )}
  </>;
}

export function Status({ children, tone }: { children: ReactNode; tone?: "good" | "bad" | "warn" }) {
  return <span className={`status ${tone ?? ""}`}>{children}</span>;
}
