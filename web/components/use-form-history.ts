"use client";

import { useEffect, useRef, type RefObject } from "react";
import { confirmDialog } from "@/lib/confirm";

export function useFormHistory(
  id: string,
  enabled: boolean,
  busy: boolean,
  dirty: boolean,
  onClose: () => void,
  skipBackRef?: RefObject<boolean>,
) {
  const historyEntry = useRef<{ url: string; mounted: boolean } | null>(null);
  const leave = useRef({ busy, dirty, onClose });
  useEffect(() => { leave.current = { busy, dirty, onClose }; }, [busy, dirty, onClose]);

  useEffect(() => {
    if (!enabled) return;
    const key = "sirkulaForm";
    const entry = historyEntry.current ?? { url: window.location.href, mounted: true };
    historyEntry.current = entry;
    entry.mounted = true;
    const isCurrent = () => window.history.state?.[key] === id && window.location.href === entry.url;
    const push = () => window.history.pushState({ ...(window.history.state && typeof window.history.state === "object" ? window.history.state : {}), [key]: id }, "", entry.url);
    if (!isCurrent()) push();

    function back() {
      if (isCurrent() || window.location.href !== entry.url) return;
      const current = leave.current;
      if (current.busy || current.dirty) {
        // Tetap di halaman dulu; tutup hanya bila pengguna setuju membuang isian.
        push();
        if (!current.busy) void confirmDialog("Buang perubahan yang belum disimpan?").then((ok) => { if (ok) current.onClose(); });
        return;
      }
      current.onClose();
    }

    window.addEventListener("popstate", back);
    return () => {
      window.removeEventListener("popstate", back);
      entry.mounted = false;
      queueMicrotask(() => {
        if (!entry.mounted && !skipBackRef?.current && isCurrent()) window.history.back();
      });
    };
  }, [id, enabled, skipBackRef]);

}
