"use client"

import {
  ArrowLeftRight,
  BookOpen,
  Boxes,
  Building2,
  CalendarClock,
  ChevronRight,
  ClipboardList,
  FileCheck2,
  FileSpreadsheet,
  GitBranch,
  History,
  Layers3,
  LayoutGrid,
  LogOut,
  Menu,
  Package,
  Percent,
  Scale,
  ServerCog,
  ShieldCheck,
  Hash,
  Search,
  Settings2,
  Users,
  Warehouse,
} from "lucide-react"
import Link from "next/link"
import { usePathname, useRouter } from "next/navigation"
import { useEffect, useState, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"

export interface ShellUser {
  name: string
  email: string
  roles: string[]
  branches: Array<{ id: string; code: string; name: string }>
  companyName: string
}

const navGroups = [
  {
    title: "Utama",
    items: [
      { href: "/", label: "Beranda", icon: LayoutGrid },
      { href: "/kontak", label: "Kontak", icon: Users },
    ],
  },
  {
    title: "Persediaan (F1)",
    items: [
      { href: "/persediaan/barang", label: "Barang & Jasa", icon: Package },
      { href: "/persediaan/gudang", label: "Gudang", icon: Warehouse },
      { href: "/persediaan/stok", label: "Saldo & Kartu Stok", icon: Boxes },
      { href: "/persediaan/dokumen", label: "Saldo Awal / Opname", icon: ClipboardList },
      { href: "/persediaan/transfer", label: "Transfer Stok", icon: ArrowLeftRight },
    ],
  },
  {
    title: "Keuangan (F1)",
    items: [
      { href: "/keuangan/akun", label: "Bagan Akun (COA)", icon: BookOpen },
      { href: "/keuangan/jurnal", label: "Jurnal Umum", icon: FileCheck2 },
      { href: "/keuangan/neraca-saldo", label: "Neraca Saldo", icon: Scale },
      { href: "/keuangan/periode", label: "Periode Akuntansi", icon: CalendarClock },
    ],
  },
  {
    title: "Pengaturan",
    items: [
      { href: "/pengaturan/perusahaan", label: "Perusahaan", icon: Building2 },
      { href: "/pengaturan/cabang", label: "Cabang", icon: GitBranch },
      { href: "/pengaturan/pengguna", label: "Pengguna & Peran", icon: ShieldCheck },
      { href: "/pengaturan/penomoran", label: "Penomoran", icon: Hash },
      { href: "/pengaturan/pajak", label: "Pajak", icon: Percent },
      { href: "/pengaturan/pemetaan-akun", label: "Pemetaan Akun", icon: Settings2 },
      { href: "/pengaturan/impor", label: "Impor Saldo Awal", icon: FileSpreadsheet },
      { href: "/pengaturan/audit", label: "Audit Log", icon: History },
      { href: "/pengaturan/sistem", label: "Sistem & Backup", icon: ServerCog },
    ],
  },
]

const allPages = navGroups.flatMap((g) => g.items)

export function F0Shell({ user, children }: { user: ShellUser | null; children: ReactNode }) {
  const pathname = usePathname()
  const router = useRouter()
  const [navOpen, setNavOpen] = useState(false)
  const [searchOpen, setSearchOpen] = useState(false)
  const [query, setQuery] = useState("")
  const [activeIndex, setActiveIndex] = useState(0)

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault()
        setSearchOpen((v) => !v)
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  if (pathname === "/login" || !user) {
    return <>{children}</>
  }

  const filteredPages = allPages.filter((p) =>
    p.label.toLowerCase().includes(query.trim().toLowerCase()),
  )

  async function handleLogout() {
    await fetch("/api/auth/sign-out", { method: "POST" })
    router.push("/login")
    router.refresh()
  }

  const initials = user.name
    .split(" ")
    .slice(0, 2)
    .map((s) => s[0]?.toUpperCase() ?? "")
    .join("")

  const currentPage = allPages.find((p) =>
    p.href === "/" ? pathname === "/" : pathname.startsWith(p.href),
  )

  const sidebarContent = (close?: () => void) => (
    <>
      <Link href="/" className="brand" onClick={close}>
        <span className="brand-mark"><Layers3 size={20} strokeWidth={2.2} /></span>
        <span>sirkula<span className="brand-period">.</span></span>
      </Link>
      <div className="sidebar-workspace">
        <div className="rounded-lg border border-border bg-white px-3 py-2">
          <div className="text-xs font-semibold truncate">{user.companyName}</div>
          <div className="text-xs text-muted-foreground truncate">
            {user.branches.length > 0
              ? user.branches.map((b) => b.code).join(", ")
              : "Belum ada cabang"}
          </div>
        </div>
      </div>
      <nav className="sidebar-nav" aria-label="Navigasi utama">
        {navGroups.map((group) => (
          <div key={group.title} className="nav-group">
            <span className="nav-label text-xs">{group.title}</span>
            {group.items.map(({ href, label, icon: Icon }) => {
              const active = href === "/" ? pathname === "/" : pathname.startsWith(href)
              return (
                <Link
                  key={href}
                  href={href}
                  onClick={close}
                  className="nav-link"
                  aria-current={active ? "page" : undefined}
                >
                  <Icon size={17} strokeWidth={1.75} />
                  <span>{label}</span>
                </Link>
              )
            })}
          </div>
        ))}
      </nav>
      <div className="sidebar-bottom">
        <div className="avatar-link">
          <span className="avatar">{initials || "U"}</span>
          <span className="avatar-text">
            <strong className="text-xs">{user.name}</strong>
            <small className="text-xs">{user.roles.join(", ") || "Tanpa peran"}</small>
          </span>
          <Button variant="ghost" size="icon" aria-label="Keluar" onClick={handleLogout}>
            <LogOut size={15} />
          </Button>
        </div>
      </div>
    </>
  )

  return (
    <div className="app-shell">
      <a className="skip-link" href="#main">Lewati ke konten</a>
      <aside className="sidebar">{sidebarContent()}</aside>
      <div className="app-main">
        <header className="topbar">
          <div className="breadcrumb">
            <Button
              variant="ghost"
              size="icon"
              className="mobile-menu"
              aria-label="Buka navigasi"
              onClick={() => setNavOpen(true)}
            >
              <Menu />
            </Button>
            <Link href="/" aria-label="Beranda" className="breadcrumb-home">
              <Layers3 size={16} />
            </Link>
            <ChevronRight size={13} className="breadcrumbs-chevron" />
            <span>{currentPage?.label ?? "Sirkula ERP"}</span>
          </div>
          <div className="top-actions">
            <Button
              variant="outline"
              className="search-trigger"
              onClick={() => {
                setQuery("")
                setActiveIndex(0)
                setSearchOpen(true)
              }}
              aria-label="Buka palet perintah"
            >
              <Search size={15} />
              <span>Cari halaman…</span>
              <kbd>⌘ K</kbd>
            </Button>
          </div>
        </header>
        <main id="main" className="main-content">{children}</main>
      </div>

      <Dialog open={navOpen} onOpenChange={setNavOpen}>
        <DialogContent className="mobile-sidebar" showCloseButton={false}>
          <DialogTitle className="sr-only">Navigasi</DialogTitle>
          <DialogDescription className="sr-only">Menu Sirkula ERP</DialogDescription>
          {sidebarContent(() => setNavOpen(false))}
        </DialogContent>
      </Dialog>

      <Dialog open={searchOpen} onOpenChange={setSearchOpen}>
        <DialogContent className="p-0 gap-0 max-w-md overflow-hidden" showCloseButton={false}>
          <DialogTitle className="sr-only">Palet perintah</DialogTitle>
          <DialogDescription className="sr-only">Pencarian halaman F0</DialogDescription>
          <div className="flex items-center gap-2 border-b px-3 py-2">
            <Search size={16} className="text-muted-foreground" />
            <Input
              autoFocus
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
                setActiveIndex(0)
              }}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") {
                  e.preventDefault()
                  setActiveIndex((i) => Math.min(i + 1, Math.max(0, filteredPages.length - 1)))
                } else if (e.key === "ArrowUp") {
                  e.preventDefault()
                  setActiveIndex((i) => Math.max(0, i - 1))
                } else if (e.key === "Enter" && filteredPages[activeIndex]) {
                  e.preventDefault()
                  setSearchOpen(false)
                  router.push(filteredPages[activeIndex].href)
                }
              }}
              placeholder="Ketik nama halaman…"
              className="border-0 shadow-none focus-visible:ring-0 h-8"
            />
            <kbd>Esc</kbd>
          </div>
          <div className="p-1.5 max-h-72 overflow-y-auto">
            {filteredPages.map((p, idx) => (
              <button
                key={p.href}
                type="button"
                className={`w-full flex items-center gap-2.5 px-2.5 py-2 rounded-md text-left text-xs ${
                  idx === activeIndex ? "bg-accent text-accent-foreground" : "hover:bg-muted"
                }`}
                onClick={() => {
                  setSearchOpen(false)
                  router.push(p.href)
                }}
              >
                <p.icon size={15} />
                <span className="font-medium">{p.label}</span>
                <ChevronRight size={13} className="ml-auto opacity-60" />
              </button>
            ))}
            {filteredPages.length === 0 && (
              <p className="px-3 py-4 text-xs text-muted-foreground">Tidak ada halaman cocok.</p>
            )}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}
