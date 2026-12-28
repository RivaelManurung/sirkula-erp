"use client";

import { Children, useEffect, useRef, type ReactNode } from "react";
import { ChevronDown } from "lucide-react";

export function ActionMenu({ label, icon, children, className = "", showLabel = false }: { label: string; icon?: ReactNode; children: ReactNode; className?: string; showLabel?: boolean }) {
  const menu = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    function outside(event: PointerEvent) {
      if (event.target instanceof Node && !menu.current?.contains(event.target)) menu.current?.removeAttribute("open");
    }
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, []);

  return <details className={`menu action-menu ${className}`} ref={menu} onKeyDown={(event) => {
    if (event.key !== "Escape" || !menu.current?.open) return;
    event.stopPropagation();
    menu.current.open = false;
    menu.current.querySelector("summary")?.focus();
  }}>
    <summary className={icon && !showLabel ? "button icon-button" : "button"} aria-label={label} title={label}>{icon}{(!icon || showLabel) && <>{label}<ChevronDown /></>}</summary>
    <div className="popover" onClick={(event) => {
      if (event.target instanceof Element && event.target.closest("a, button") && !event.target.closest("[data-keep-open]")) {
        menu.current?.removeAttribute("open");
      }
    }}>{Children.toArray(children)}</div>
  </details>;
}

export async function copyLink(url: string) {
  await navigator.clipboard.writeText(new URL(url, window.location.origin).href);
}
