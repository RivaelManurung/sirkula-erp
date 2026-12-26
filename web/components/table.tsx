import { ChevronLeft, ChevronRight, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

export type Column<T> = { key: string; label: string; numeric?: boolean; render: (row: T) => ReactNode };

export function EmptyState({ icon: Icon, title, description, action }: {
  icon: LucideIcon; title: string; description?: string; action?: ReactNode;
}) {
  return <section className="empty" aria-live="polite"><div>
    <span className="empty-icon"><Icon /></span>
    <h2>{title}</h2>
    {description && <p>{description}</p>}
    {action && <div className="empty-actions">{action}</div>}
  </div></section>;
}

export function DataTable<T extends { id: string }>({ columns, rows, title, compact, offset, total, pageSize, onPage }: {
  columns: Column<T>[]; rows: T[]; title: string; compact?: boolean; offset?: number; total?: number; pageSize?: number; onPage?: (offset: number) => void;
}) {
  return <>
    <div className={compact ? "table-region compact" : "table-region"} tabIndex={0} role="region" aria-label={title}>
      <table aria-label={title}>
        <thead><tr>{columns.map((column) => <th scope="col" key={column.key} className={column.numeric ? "numeric" : undefined}>{column.label}</th>)}</tr></thead>
        <tbody>{rows.map((row) => <tr key={row.id}>{columns.map((column) => <td key={column.key} className={column.numeric ? "numeric" : undefined}>{column.render(row)}</td>)}</tr>)}</tbody>
      </table>
    </div>
    {offset !== undefined && total !== undefined && pageSize && onPage && (
      <nav className="pagination" aria-label="Halaman daftar">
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
