"use client";

import { useEffect, useId, useRef, useState } from "react";

// Panel melayang berbasis Popover API: tetap tampil di atas dialog dan tabel.
export function usePopover(minWidth: number) {
  const id = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);

  function place() {
    const button = trigger.current;
    const box = panel.current;
    if (!button || !box) return;
    const rect = button.getBoundingClientRect();
    const width = Math.max(rect.width, minWidth);
    box.style.width = `${width}px`;
    box.style.left = `${Math.max(8, Math.min(rect.left, window.innerWidth - width - 8))}px`;
    const below = window.innerHeight - rect.bottom;
    const up = below < box.offsetHeight + 12 && rect.top > below;
    box.style.top = up ? "auto" : `${rect.bottom + 4}px`;
    box.style.bottom = up ? `${window.innerHeight - rect.top + 4}px` : "auto";
  }

  useEffect(() => {
    if (!open) return;
    place();
    function onScroll(event: Event) {
      if (!panel.current?.contains(event.target as Node)) panel.current?.hidePopover();
    }
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", onScroll, true);
      window.removeEventListener("resize", place);
    };
  });

  return {
    open,
    trigger,
    panel,
    triggerProps: { type: "button" as const, ref: trigger, popoverTarget: id, "aria-expanded": open },
    panelProps: {
      id,
      ref: panel,
      popover: "auto" as const,
      onToggle: (event: React.ToggleEvent<HTMLDivElement>) => setOpen(event.newState === "open"),
      // Panel berada di dalam <label> formulir; cegah klik kosong memicu tombol lagi.
      onClick: (event: React.MouseEvent) => event.preventDefault(),
    },
    close: () => {
      panel.current?.hidePopover();
      trigger.current?.focus();
    },
  };
}
