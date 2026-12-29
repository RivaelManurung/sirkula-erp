"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { Bell, Building2, ChevronDown, ChevronRight, LogOut, PanelLeft, Search, Server, Settings2, ShieldCheck, Table2, UserRound } from "lucide-react";
import { canAccessScreen, home, modules as allModules, reportTitles } from "@/lib/navigation";
import { ThemePicker } from "./theme";
import { moduleIcons, type ModuleTitle } from "./module-icons";
import { companyLogo } from "@/lib/display-preferences";
import { useDisplayPreferences } from "./display-preferences";
import { Brand } from "./brand";
import { useSession } from "./session";
import { documentHref } from "@/lib/document-links";
import { api, has } from "@/lib/api";
import { workspaceOf, workspacePath } from "@/lib/workspaces";

// Dikelompokkan berdasarkan judul agar tidak bergantung pada alamat rute.
const sidebarGroups = [
  { title: "Organisasi", icon: Building2, items: ["Cabang", "Penomoran", "Custom Field", "Template Cetak"] },
  { title: "Akses", icon: ShieldCheck, items: ["Hak Efektif", "Default & Sandi", "Audit"] },
  { title: "Sistem", icon: Server, items: ["Pengaturan Sistem", "Sistem", "Lingkungan Uji & Kesiapan", "Token API", "Webhook"] },
  { title: "Laporan", icon: Table2, items: reportTitles },
  { title: "Pengaturan", icon: Settings2, items: ["Gudang", "Satuan", "Kategori Barang", "Bagan Akun", "Periode", "Tahun Buku", "Dimensi", "Pemetaan Akun", "Rekening Kas & Bank", "Jenis Potongan PPh", "Template Jurnal", "Template Syarat & Ketentuan", "Aturan Persetujuan", "Daftar Harga", "Pengaturan Penjualan", "Dana Kas Kecil", "Tutup Periode & Tahun", "Kategori Aset", "Delegasi Persetujuan", "Lokasi Bin/Rak", "Pengaturan SDM", "Pengaturan Payroll", "Pusat Kerja", "Urutan Operasi"] },
];

type NotificationItem = {
  id: string;
  title?: string;
  message?: string;
  body?: string;
  readAt?: string | null;
  isRead?: boolean;
  createdAt?: string;
  entity?: string;
  entityId?: string;
};

const searchChips = [
  { key: "all", label: "Semua", types: "" },
  { key: "page", label: "Halaman", types: "" },
  { key: "item", label: "Barang", types: "item" },
  { key: "party", label: "Kontak", types: "party" },
  { key: "sales", label: "Penjualan", types: "quotation,sales_order,delivery_note,sales_invoice" },
  { key: "purchasing", label: "Pembelian", types: "purchase_request,purchase_order,goods_receipt,vendor_bill" },
  { key: "inventory", label: "Persediaan", types: "warehouse,stock_transfer" },
  { key: "accounting", label: "Akuntansi", types: "account,fixed_asset,journal_entry" },
  { key: "employee", label: "Karyawan", types: "employee" },
] as const;

type SearchChip = (typeof searchChips)[number]["key"];

export function Shell({ children }: { children: React.ReactNode }) {
  const path = usePathname();
  const user = useSession();
  const { company } = useDisplayPreferences();
  const logo = companyLogo(company);
  const [logoutError, setLogoutError] = useState("");
  const [loggingOut, setLoggingOut] = useState(false);
  const modules = allModules.map((module) => ({
    ...module, screens: module.screens.filter((screen) => !screen.hidden && canAccessScreen(user, screen)),
  })).filter((module) => module.screens.length);
  const currentScreen = (href: string) => href === path || (href !== "/" && path.startsWith(href + "/"));
  const active = modules.find((module) => path === workspacePath(module.title) && path !== "/")
    ?? modules.find((module) => module.screens.some((screen) => currentScreen(screen.path))) ?? modules[0];
  const [sidebarOpen, setSidebarOpen] = useState<boolean | null>(null);
  const [search, setSearch] = useState("");
  const [searchChip, setSearchChip] = useState<SearchChip>("all");
  const [dataResults, setDataResults] = useState<{ key: string; items: { type: string; label: string; id: string; code?: string; title: string }[]; error?: string }>();
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [notificationError, setNotificationError] = useState("");
  const [notificationLimit, setNotificationLimit] = useState(20);
  const [notificationTotal, setNotificationTotal] = useState(0);
  const notificationRequest = useRef<AbortController | null>(null);
  const [selected, setSelected] = useState(0);
  const [notifications, setNotifications] = useState<NotificationItem[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const palette = useRef<HTMLDialogElement>(null);

  async function loadNotifications() {
    notificationRequest.current?.abort();
    const controller = new AbortController();
    notificationRequest.current = controller;
    setNotificationError("");
    try {
      const r = await api<{ data?: NotificationItem[]; unreadCount?: number; total?: number }>(`/notifications?limit=${notificationLimit}&unreadOnly=${unreadOnly}`, { signal: controller.signal });
      if (controller.signal.aborted) return;
      setNotificationTotal(r.total ?? r.data?.length ?? 0);
      setNotifications(r.data ?? []);
      setUnreadCount(typeof r.unreadCount === "number" ? r.unreadCount : (r.data ?? []).filter((n) => !n.isRead && !n.readAt).length);
    } catch (error) {
      if (!controller.signal.aborted) setNotificationError((error as Error).message);
    }
  }

  useEffect(() => {
    void loadNotifications();
    return () => notificationRequest.current?.abort();
  }, [path, unreadOnly, notificationLimit]);

  async function markRead(id: string) {
    try {
      await api(`/notifications/${encodeURIComponent(id)}/read`, { method: "POST" });
      await loadNotifications();
    } catch (error) {
      setNotificationError((error as Error).message);
    }
  }

  async function markAllRead() {
    try {
      await api("/notifications/read-all", { method: "POST" });
      await loadNotifications();
    } catch (error) {
      setNotificationError((error as Error).message);
    }
  }

  async function generateNotifications() {
    try {
      await api("/notifications/generate", { method: "POST" });
      await loadNotifications();
    } catch (error) {
      setNotificationError((error as Error).message);
    }
  }

  const keyword = search.trim();
  const activeChip = searchChips.find((chip) => chip.key === searchChip) ?? searchChips[0];
  const searchKey = `${searchChip}:${keyword}`;
  const shouldSearchData = !!keyword && searchChip !== "page";
  useEffect(() => {
    if (!shouldSearchData) return;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => {
      const qs = new URLSearchParams({ q: keyword, limit: "5" });
      if (activeChip.types) qs.set("types", activeChip.types);
      api<{ data: { results: NonNullable<typeof dataResults>["items"] } }>(`/search?${qs}`, { signal: controller.signal })
        .then(({ data }) => { if (!controller.signal.aborted) setDataResults({ key: searchKey, items: data.results ?? [] }); })
        .catch((error: Error) => { if (!controller.signal.aborted) setDataResults({ key: searchKey, items: [], error: error.message }); });
    }, 180);
    return () => { window.clearTimeout(timeout); controller.abort(); };
  }, [keyword, searchChip, searchKey, shouldSearchData, activeChip.types]);
  const found = shouldSearchData && dataResults?.key === searchKey ? dataResults : undefined;
  const results = [
    ...(searchChip === "all" || searchChip === "page"
      ? modules.flatMap((module) => module.screens)
        .filter((screen) => screen.title.toLocaleLowerCase("id").includes(keyword.toLocaleLowerCase("id")))
        .map((screen) => ({ href: screen.path, title: screen.title, icon: screen.icon, label: "Halaman", code: "" }))
      : []),
    ...(found?.items ?? []).flatMap((result) => {
      const href = documentHref(result.type, result.id);
      return href ? [{ href, title: result.title || result.code || result.label, label: result.label, code: result.code, icon: undefined }] : [];
    }),
  ];

  const sidebarScreens = [{ ...home, path: workspacePath(active.title) }, ...active.screens.filter((screen) => screen !== home)];
  const sidebarLink = ({ path: href, title, icon: Icon }: (typeof sidebarScreens)[number], nested = false) => (
    <Link className="sidebar-link" key={href} href={href} aria-current={currentScreen(href) ? "page" : undefined}>{!nested && <Icon />}{title}</Link>
  );

  function openPalette() {
    setSearch("");
    setSearchChip("all");
    setSelected(0);
    if (!palette.current?.open) palette.current?.showModal();
  }

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        openPalette();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  return (
    <div className={`shell sidebar-${sidebarOpen === null ? "auto" : sidebarOpen ? "open" : "closed"}`}>
      <nav className="rail" aria-label="Modul">
        <Link href="/" className="rail-brand" aria-label="Sirkula ERP">{logo ? <img className="company-logo" src={logo} alt="" /> : <Brand />}</Link>
        <div className="rail-group">
          <button className="rail-button" aria-label="Cari halaman dan data" title="Cari halaman dan data (Ctrl / ⌘ K)" onClick={openPalette}><Search /></button>
          <details className="rail-details">
            <summary className="rail-button" aria-label="Notifikasi" title="Notifikasi" style={{ position: "relative" }} onClick={() => void loadNotifications()}>
              <Bell />
              {unreadCount > 0 && <span className="notif-badge" style={{ position: "absolute", top: 4, right: 4, width: 8, height: 8, borderRadius: 99, background: "#ef4444" }} />}
            </summary>
            <div className="popover rail-popover" style={{ width: 320, maxHeight: 380, overflowY: "auto" }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
                <strong>Notifikasi {unreadCount > 0 ? `(${unreadCount})` : ""}</strong>
                <span className="inline-actions" style={{ gap: 4 }}>
                  {unreadCount > 0 && <button type="button" className="button" style={{ fontSize: 11, padding: "2px 6px" }} onClick={() => void markAllRead()}>Tandai semua</button>}
                  {has(user, "admin_settings:create") && <button type="button" className="button" style={{ fontSize: 11, padding: "2px 6px" }} onClick={() => void generateNotifications()}>Pindai</button>}
                </span>
              </div>
              <div className="segmented" role="group" aria-label="Tampilan notifikasi">
                <button type="button" aria-pressed={!unreadOnly} onClick={() => { if (unreadOnly) setNotifications([]); setUnreadOnly(false); setNotificationLimit(20); }}>Semua</button>
                <button type="button" aria-pressed={unreadOnly} onClick={() => { if (!unreadOnly) setNotifications([]); setUnreadOnly(true); setNotificationLimit(20); }}>Belum dibaca</button>
              </div>
              {notificationError && <p role="alert">{notificationError}</p>}
              {notifications.length === 0 ? <p className="muted">Belum ada notifikasi.</p> : (
                <ul style={{ listStyle: "none", padding: 0, display: "grid", gap: 6 }}>
                  {notifications.map((n) => {
                    const unread = !n.isRead && !n.readAt;
                    const href = n.entity && n.entityId ? documentHref(n.entity, n.entityId) : undefined;
                    return (
                      <li key={n.id} style={{ borderBottom: "1px solid var(--border)", paddingBottom: 6, opacity: unread ? 1 : 0.65 }}>
                        <div style={{ fontSize: 12, fontWeight: unread ? 600 : 400 }}>
                          {href ? <Link href={href} onClick={(event) => {
                            event.currentTarget.closest("details")?.removeAttribute("open");
                            if (unread) void markRead(n.id);
                          }}>{n.title ?? n.message ?? n.body ?? "Notifikasi"}</Link> : n.title ?? n.message ?? n.body ?? "Notifikasi"}
                        </div>
                        {n.title && (n.message || n.body) && <div className="muted" style={{ fontSize: 11 }}>{n.message ?? n.body}</div>}
                        {unread && <button type="button" className="button" style={{ fontSize: 10, padding: "1px 5px", marginTop: 4 }} onClick={() => void markRead(n.id)}>Sudah dibaca</button>}
                      </li>
                    );
                  })}
                </ul>
              )}
              {notificationTotal > notifications.length && notificationLimit < 200 && <button type="button" className="button" onClick={() => setNotificationLimit((limit) => limit + 20)}>Muat lagi</button>}
            </div>
          </details>
        </div>
        <div className="rail-group">
          {modules.map(({ title, screens }) => {
            const Icon = moduleIcons[title as ModuleTitle];
            return (
            <Link key={title} href={workspaceOf(title) ? workspacePath(title) : screens[0].path} className="rail-button" title={title} aria-label={title}
              aria-current={active.title === title ? "true" : undefined}><Icon /></Link>
            );
          })}
        </div>
        <details className="rail-details account">
          <summary className="rail-button avatar" title="Akun dan tampilan" aria-label="Akun dan tampilan">{user.name.trim().split(/\s+/).slice(0, 2).map((name) => name[0]).join("").toUpperCase() || <UserRound />}</summary>
          <div className="popover rail-popover account-popover">
            <ThemePicker />
            <strong>{user.name}</strong>
            <span className="muted">{user.email}</span>
            {logoutError && <p role="alert" className="form-message">{logoutError}</p>}
            <button type="button" className="button" disabled={loggingOut} onClick={async () => {
              setLoggingOut(true);
              setLogoutError("");
              try {
                await api("/auth/logout", { method: "POST" });
                window.location.replace("/login");
              } catch (error) {
                setLogoutError((error as Error).message);
                setLoggingOut(false);
              }
            }}><LogOut /> Keluar</button>
          </div>
        </details>
      </nav>

      <aside className="sidebar" id="sidebar">
        <details className="module-picker">
          <summary>{active.title}<ChevronDown /></summary>
          <nav className="popover" aria-label="Pilih modul">
            {modules.map((module) => (
              <Link key={module.title} href={workspaceOf(module.title) ? workspacePath(module.title) : module.screens[0].path} onClick={(event) => {
                event.currentTarget.closest("details")?.removeAttribute("open");
              }}>{module.title}</Link>
            ))}
          </nav>
        </details>
        <nav className="sidebar-nav" aria-label={active.title}>
          {sidebarScreens.filter((screen) => !sidebarGroups.some((group) => group.items.includes(screen.title))).map((screen) => sidebarLink(screen))}
          {sidebarGroups.map(({ title, icon: Icon, items }) => {
            const screens = sidebarScreens.filter((screen) => items.includes(screen.title));
            if (!screens.length) return null;
            return (
              <details className="sidebar-group" key={`${active.title}-${title}`} open={screens.some((screen) => currentScreen(screen.path)) || undefined}>
                <summary className="sidebar-link"><span><Icon />{title}</span><ChevronRight /></summary>
                <div>{screens.map((screen) => sidebarLink(screen, true))}</div>
              </details>
            );
          })}
        </nav>
        <div className="sidebar-footer">Sirkula ERP</div>
      </aside>

      <main id="konten" tabIndex={-1} className="workspace">
        <button className="button icon-button sidebar-toggle" aria-label="Tampilkan atau ciutkan sidebar" aria-controls="sidebar"
          aria-expanded={sidebarOpen ?? undefined}
          onClick={() => setSidebarOpen((open) => !(open ?? !window.matchMedia("(max-width: 760px)").matches))}><PanelLeft /></button>
        {children}
      </main>

      <dialog ref={palette} className="dialog palette">
        <form onSubmit={(event) => {
          event.preventDefault();
          const item = results[selected];
          if (item) palette.current?.querySelectorAll("a")[selected]?.click();
        }}>
          <label className="palette-input"><Search />
            <input autoFocus value={search} placeholder="Cari halaman, barang, kontak, atau dokumen…" aria-label="Cari halaman dan data"
              onChange={(event) => { setSearch(event.target.value); setSelected(0); }}
              onKeyDown={(event) => {
                if (!results.length || !["ArrowUp", "ArrowDown"].includes(event.key)) return;
                event.preventDefault();
                setSelected((current) => (current + (event.key === "ArrowDown" ? 1 : results.length - 1)) % results.length);
              }} />
            <button type="button" className="button" onClick={() => palette.current?.close()}>Tutup</button>
          </label>
          <div className="palette-chips" role="group" aria-label="Filter jenis pencarian">
            {searchChips.map((chip) => (
              <button key={chip.key} type="button" className="palette-chip" aria-pressed={searchChip === chip.key}
                onClick={() => { setSearchChip(chip.key); setSelected(0); }}>{chip.label}</button>
            ))}
          </div>
          <div className="palette-results">
            {results.map(({ href, title, icon: Icon, label, code }, index) => (
              <Link key={`${label}:${href}`} href={href} className={index === selected ? "highlight" : undefined}
                onClick={() => palette.current?.close()}>{Icon && <Icon />} {title}{code && code !== title && <span className="muted">{code}</span>}<span className="badge">{label}</span></Link>
            ))}
            {shouldSearchData && !found && <p className="muted" role="status">Mencari data…</p>}
            {found?.error && <p role="alert">{found.error}</p>}
            {!results.length && (!shouldSearchData || (found && !found.error)) && <p>{searchChip !== "all" && searchChip !== "page" && !keyword ? "Ketik kata kunci untuk mencari data." : "Halaman atau data tidak ditemukan."}</p>}
          </div>
        </form>
      </dialog>
    </div>
  );
}
