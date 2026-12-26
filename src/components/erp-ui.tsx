import { ArrowLeft, CircleAlert, FileText, Search } from "lucide-react"
import Link from "next/link"
import type { ReactNode } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import type { Field } from "@/lib/catalog"
import { dateLabel, idr, rupiah } from "@/lib/demo"

const tones: Record<string, string> = {
  Selesai: "green", Diterima: "green", Disetujui: "green", Dicatat: "green", Cocok: "green", Diposting: "green", Aman: "green",
  Diproses: "violet", Dikirim: "violet", "Dalam perjalanan": "violet",
  Menunggu: "amber", Diperiksa: "amber", Ditinjau: "amber", "Belum cocok": "amber",
  "Jatuh tempo": "red", "Stok menipis": "red",
}

export function StatusBadge({ status }: { status: string }) {
  return <Badge variant="outline" className={`status-badge tone-${tones[status] ?? "neutral"}`}><span className="status-dot" />{status}</Badge>
}

export function PageHeading({ title, description, children, back }: { title: string; description?: string; children?: ReactNode; back?: { href: string; label: string } }) {
  return (
    <div className="page-intro">
      <div>
        {back && <Link href={back.href} className="back-link"><ArrowLeft size={15} />{back.label}</Link>}
        <h1>{title}</h1>
        {description && <p>{description}</p>}
      </div>
      {children && <div className="page-actions">{children}</div>}
    </div>
  )
}

export function EmptyState({ type = "query", children }: { type?: "query" | "entry"; children?: ReactNode }) {
  const Icon = type === "query" ? Search : FileText
  return (
    <div className="empty-state">
      <Icon size={24} />
      <strong>{type === "query" ? "Tidak ada hasil" : "Dokumen tidak ditemukan"}</strong>
      <p>{type === "query" ? "Coba kata kunci atau filter yang berbeda." : "Dokumen mungkin tersedia di browser atau cabang lain."}</p>
      {children}
    </div>
  )
}

export function MissingEntry({ path, title }: { path: string; title: string }) {
  return <div className="panel"><EmptyState type="entry"><Button asChild variant="outline"><Link href={`/${path}`}>Kembali ke {title.toLowerCase()}</Link></Button></EmptyState></div>
}

export function FieldValue({ field, value, href }: { field: Field; value?: string; href?: string }) {
  if (!value) return <span className="muted">—</span>
  if (href) return <Link className="text-link" href={href}>{value}</Link>
  if (field.type === "money") return <span className="tabular">{rupiah(Number(value))}</span>
  if (field.type === "number") return <span className="tabular">{idr.format(Number(value))}</span>
  if (field.type === "date") return <time dateTime={value}>{dateLabel(value)}</time>
  return <>{value}</>
}

export function DemoNotice() {
  return <div className="demo-notice"><CircleAlert size={16} /><span>Perubahan tersimpan di browser ini sebagai data demo.</span></div>
}
