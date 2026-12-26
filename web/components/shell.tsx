"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { Bell, ChevronDown, LogOut, PanelLeft, Search, UserRound } from "lucide-react";
import { home, modules as allModules } from "@/lib/navigation";
import { ThemePicker } from "./theme";
import { Brand } from "./brand";
import { useSession } from "./session";
import { api, has } from "@/lib/api";

export function Shell({ children }: { children: React.ReactNode }) {
  const path = usePathname();
  const user = useSession();
  const [logoutError, setLogoutError] = useState("");
  const [loggingOut, setLoggingOut] = useState(false);
  const modules = allModules.map((module) => ({
    ...module, screens: module.screens.filter((screen) => !screen.permissions || has(user, screen.permissions)),
  })).filter((module) => module.screens.length);
  const currentScreen = (href: string) => href === path || (href !== "/" && path.startsWith(href + "/"));
  const active = modules.find((module) => module.screens.some((screen) => currentScreen(screen.path))) ?? modules[0];
  const [sidebarOpen, setSidebarOpen] = useState<boolean | null>(null);
  const [search, setSearch] = useState("");
  const [selected, setSelected] = useState(0);
  const palette = useRef<HTMLDialogElement>(null);

  const results = modules.flatMap((module) => module.screens)
    .filter((screen) => screen.title.toLocaleLowerCase("id").includes(search.toLocaleLowerCase("id")));

  function openPalette() {
    setSearch("");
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
        <Link href="/" className="rail-brand" aria-label="Sirkula ERP"><Brand /></Link>
        <div className="rail-group">
          <button className="rail-button" aria-label="Cari halaman" title="Cari halaman (Ctrl / ⌘ K)" onClick={openPalette}><Search /></button>
          <details className="rail-details">
            <summary className="rail-button" aria-label="Notifikasi" title="Notifikasi"><Bell /></summary>
            <div className="popover rail-popover">Belum ada notifikasi.</div>
          </details>
        </div>
        <div className="rail-group">
          {modules.map(({ title, icon: Icon, screens }) => (
            <Link key={title} href={screens[0].path} className="rail-button" title={title} aria-label={title}
              aria-current={active.title === title ? "true" : undefined}><Icon /></Link>
          ))}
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
              <Link key={module.title} href={module.screens[0].path} onClick={(event) => {
                event.currentTarget.closest("details")?.removeAttribute("open");
              }}>{module.title}</Link>
            ))}
          </nav>
        </details>
        <nav className="sidebar-nav" aria-label={active.title}>
          {(active.screens.includes(home) ? active.screens : [home, ...active.screens]).map(({ path: href, title, icon: Icon }) => (
            <Link className="sidebar-link" key={href} href={href} aria-current={currentScreen(href) ? "page" : undefined}><Icon />{title}</Link>
          ))}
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
            <input autoFocus value={search} placeholder="Cari halaman…" aria-label="Cari halaman"
              onChange={(event) => { setSearch(event.target.value); setSelected(0); }}
              onKeyDown={(event) => {
                if (!results.length || !["ArrowUp", "ArrowDown"].includes(event.key)) return;
                event.preventDefault();
                setSelected((current) => (current + (event.key === "ArrowDown" ? 1 : results.length - 1)) % results.length);
              }} />
            <button type="button" className="button" onClick={() => palette.current?.close()}>Tutup</button>
          </label>
          <div className="palette-results">
            {results.map(({ path: href, title, icon: Icon }, index) => (
              <Link key={href} href={href} className={index === selected ? "highlight" : undefined}
                onClick={() => palette.current?.close()}><Icon /> {title}</Link>
            ))}
            {!results.length && <p>Halaman tidak ditemukan.</p>}
          </div>
        </form>
      </dialog>
    </div>
  );
}
