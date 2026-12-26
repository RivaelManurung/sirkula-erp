"use client"

import {
  Bell, Building2, ChartNoAxesCombined, Check, ChevronsUpDown, ChevronRight, CircleHelp,
  ContactRound, FileText, LayoutGrid, Layers3, Menu, Package, PanelTop, Search, Settings2,
  ShoppingBag, ShoppingCart, Truck, WalletCards,
} from "lucide-react"
import Link from "next/link"
import { usePathname, useRouter } from "next/navigation"
import { useEffect, useMemo, useState, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { modules } from "@/lib/catalog"
import { sections, type Section } from "@/lib/demo"
import { resolveRoute } from "@/lib/routes"
import { updateWorkspace, useWorkspace, visibleAtBranch } from "@/lib/store"

const navGroups = [
  { title: "Workspace", items: [{ id: "ringkasan", icon: LayoutGrid }] },
  { title: "Operasional", items: [{ id: "penjualan", icon: ShoppingBag }, { id: "pembelian", icon: ShoppingCart }, { id: "persediaan", icon: Package }, { id: "pengiriman", icon: Truck }] },
  { title: "Bisnis", items: [{ id: "keuangan", icon: WalletCards }, { id: "kontak", icon: ContactRound }, { id: "laporan", icon: ChartNoAxesCombined }] },
] satisfies { title: string; items: { id: Section; icon: typeof LayoutGrid }[] }[]

const sectionHref = (section: Section) => section === "ringkasan" ? "/" : `/${section}`

export function BranchPicker() {
  const { branch, company } = useWorkspace()
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" className="workspace-picker">
          <span className="workspace-icon"><Building2 size={16} /></span>
          <span className="workspace-text"><strong>{company}</strong><small>{branch}</small></span>
          <ChevronsUpDown className="picker-arrow" size={13} />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent className="w-48">
        {["Semua cabang", "Jakarta", "Surabaya"].map((option) => (
          <DropdownMenuItem key={option} onSelect={() => updateWorkspace((data) => ({ ...data, branch: option }))}>
            {option}{branch === option && <Check className="ml-auto" size={14} />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Sidebar({ section, close }: { section: Section; close?: () => void }) {
  return (
    <>
      <Link href="/" className="brand" onClick={close}><span className="brand-mark"><Layers3 size={20} strokeWidth={2.2} /></span><span>sirkula<span className="brand-period">.</span></span></Link>
      <div className="sidebar-workspace"><BranchPicker /></div>
      <nav className="sidebar-nav" aria-label="Navigasi utama">
        {navGroups.map((group) => (
          <div key={group.title} className="nav-group">
            <span className="nav-label">{group.title}</span>
            {group.items.map(({ id, icon: Icon }) => (
              <Link key={id} href={sectionHref(id)} onClick={close} className="nav-link" aria-current={section === id ? "page" : undefined}>
                <Icon size={17} strokeWidth={1.75} /><span>{sections[id].label}</span>
              </Link>
            ))}
          </div>
        ))}
      </nav>
      <div className="sidebar-bottom">
        <Link href="/pengaturan" onClick={close} className="nav-link" aria-current={section === "pengaturan" ? "page" : undefined}>
          <Settings2 size={17} strokeWidth={1.75} /><span>Pengaturan</span>
        </Link>
        <Link href="/pengaturan/profil" onClick={close} className="avatar-link">
          <span className="avatar">RA</span><span className="avatar-text"><strong>Rivael Aditya</strong><small>Admin workspace</small></span><ChevronsUpDown size={13} />
        </Link>
      </div>
    </>
  )
}

function SearchModal({ open, onOpenChange }: { open: boolean; onOpenChange: (value: boolean) => void }) {
  const [query, setQuery] = useState("")
  const { entries, branch } = useWorkspace()
  const router = useRouter()
  const needle = query.trim().toLowerCase()
  const pages = [
    ...navGroups.flatMap(({ items }) => items.map(({ id }) => ({ title: sections[id].label, href: sectionHref(id), detail: "Halaman" }))),
    ...Object.values(modules).filter(({ path }) => path.includes("/")).map((module) => ({ title: module.title, href: `/${module.path}`, detail: "Halaman" })),
  ]
  const docs = needle ? Object.entries(entries).flatMap(([path, rows]) => rows.filter((row) => visibleAtBranch(row, branch)).map((row) => ({
    title: row.id, href: `/${path}/${row.id}`, detail: row.values.name || row.values.party || modules[path].title,
  }))) : []
  const results = [...docs, ...pages].filter(({ title, detail }) => `${title} ${detail}`.toLowerCase().includes(needle)).slice(0, 7)

  function navigate(href: string) {
    setQuery("")
    onOpenChange(false)
    router.push(href)
  }

  return (
    <Dialog open={open} onOpenChange={(value) => { onOpenChange(value); if (!value) setQuery("") }}>
      <DialogContent className="search-dialog" showCloseButton={false}>
        <DialogTitle className="sr-only">Pencarian workspace</DialogTitle>
        <DialogDescription className="sr-only">Cari halaman, produk, kontak, atau nomor dokumen.</DialogDescription>
        <form className="search-field" onSubmit={(event) => { event.preventDefault(); if (results[0]) navigate(results[0].href) }}>
          <Search size={18} />
          <Input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Cari dokumen atau halaman…" aria-label="Cari dokumen atau halaman" />
          <kbd>Esc</kbd>
        </form>
        <div className="search-results">
          <div className="search-caption">{needle ? "Hasil pencarian" : "Buka halaman"}</div>
          {results.map((item) => (
            <button type="button" key={item.href} className="search-result" onClick={() => navigate(item.href)}>
              {item.detail === "Halaman" ? <PanelTop size={16} /> : <FileText size={16} />}
              <strong>{item.title}</strong><span>{item.detail}</span><ChevronRight size={14} />
            </button>
          ))}
          {!results.length && <p className="search-empty">Tidak ada hasil untuk “{query}”.</p>}
        </div>
      </DialogContent>
    </Dialog>
  )
}

export function Shell({ children }: { children: ReactNode }) {
  const pathname = usePathname()
  const [searchOpen, setSearchOpen] = useState(false)
  const [navOpen, setNavOpen] = useState(false)
  const [helpOpen, setHelpOpen] = useState(false)
  const segments = pathname.split("/").filter(Boolean)
  const section = Object.hasOwn(sections, segments[0] ?? "") ? segments[0] as Section : "ringkasan"
  const route = resolveRoute(segments)
  const { entries, branch } = useWorkspace()
  const notifications = useMemo(() => {
    return ["pembelian", "keuangan"].flatMap((path) => entries[path]
      .filter((row) => visibleAtBranch(row, branch) && ["Menunggu", "Jatuh tempo"].includes(row.values.status))
      .map((row) => ({ href: `/${path}/${row.id}`, id: row.id, status: row.values.status })))
  }, [entries, branch])

  useEffect(() => {
    function openSearch(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault()
        setSearchOpen((open) => !open)
      }
    }
    window.addEventListener("keydown", openSearch)
    return () => window.removeEventListener("keydown", openSearch)
  }, [])

  const sublabel = route?.module?.title ?? (route?.view === "report" ? route.report.title : route?.view === "profile" ? "Profil" : null)
  const crumbTitle = route?.view === "new" ? "Buat transaksi" : route?.view === "activity" ? "Aktivitas transaksi" : sections[section].label

  return (
    <div className="app-shell">
      <a className="skip-link" href="#main">Lewati ke konten</a>
      <aside className="sidebar"><Sidebar section={section} /></aside>
      <div className="app-main">
        <header className="topbar">
          <div className="breadcrumb">
            <Button variant="ghost" size="icon" className="mobile-menu" aria-label="Buka navigasi" onClick={() => setNavOpen(true)}><Menu /></Button>
            <Link href="/" aria-label="Beranda workspace" className="breadcrumb-home"><Layers3 size={16} /></Link>
            <ChevronRight size={13} className="breadcrumbs-chevron" />
            <Link href={route?.view === "new" ? "/baru" : route?.view === "activity" ? "/aktivitas" : sectionHref(section)}>{crumbTitle}</Link>
            {sublabel && sublabel !== crumbTitle && route && route.view !== "list" && <><ChevronRight size={13} className="breadcrumbs-chevron" /><span className="breadcrumb-detail">{sublabel}</span></>}
          </div>
          <div className="top-actions">
            <Button variant="outline" className="search-trigger" onClick={() => setSearchOpen(true)} aria-label="Buka pencarian">
              <Search size={16} /><span>Cari di workspace</span><kbd>⌘ K</kbd>
            </Button>
            <Button variant="ghost" size="icon" className="help-trigger" aria-label="Bantuan" onClick={() => setHelpOpen(true)}><CircleHelp size={18} /></Button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button size="icon" variant="ghost" className="notification-button" aria-label="Notifikasi">
                  <Bell size={17} />{notifications.length > 0 && <span className="notification-dot" />}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="notification-menu">
                <div className="menu-heading">Notifikasi</div>
                {notifications.slice(0, 6).map(({ href, id, status }) => <DropdownMenuItem key={id} asChild><Link href={href}><FileText size={15} />{id}<span className="menu-status">{status}</span></Link></DropdownMenuItem>)}
                {!notifications.length && <p className="menu-empty">Tidak ada notifikasi.</p>}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </header>
        <main id="main" className="main-content">{children}</main>
      </div>
      <SearchModal open={searchOpen} onOpenChange={setSearchOpen} />
      <Dialog open={navOpen} onOpenChange={setNavOpen}>
        <DialogContent className="mobile-sidebar" showCloseButton={false}>
          <DialogTitle className="sr-only">Navigasi utama</DialogTitle><DialogDescription className="sr-only">Menu Sirkula ERP</DialogDescription>
          <Sidebar section={section} close={() => setNavOpen(false)} />
        </DialogContent>
      </Dialog>
      <Dialog open={helpOpen} onOpenChange={setHelpOpen}>
        <DialogContent className="help-dialog">
          <DialogTitle>Bantuan workspace</DialogTitle>
          <DialogDescription>Gunakan pencarian untuk menemukan nomor dokumen, nama mitra, atau halaman. Pilih cabang lewat menu di sidebar.</DialogDescription>
          <div className="help-shortcut"><span>Pencarian cepat</span><kbd>⌘ K / Ctrl K</kbd></div>
        </DialogContent>
      </Dialog>
    </div>
  )
}
