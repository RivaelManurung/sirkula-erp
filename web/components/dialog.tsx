"use client";

import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from "react";
import { useFormHistory } from "./use-form-history";
import { X } from "lucide-react";
import { confirmDialog } from "@/lib/confirm";

type DialogProps = {
  title: ReactNode;
  description?: string;
  children: ReactNode;
  /** Tanpa onClose, dialog hanya bisa ditutup lewat tombol di isinya (misalnya rahasia sekali tampil). */
  onClose?: () => void;
  /** Sedang menyimpan: tombol tutup dan Esc dinonaktifkan. */
  busy?: boolean;
  size?: "wide" | "full";
  className?: string;
  /** Tampil menyatu dengan halaman, bukan melayang di atasnya. */
  inline?: boolean;
  closeOnBackdrop?: boolean;
  trackChanges?: boolean;
  skipBackRef?: RefObject<boolean>;
};

/** Satu-satunya kerangka modal: posisi, judul, tombol tutup, Esc, dan klik latar diatur di sini. */
export function Dialog({ title, description, children, onClose, busy, size, className, inline, closeOnBackdrop, trackChanges, skipBackRef }: DialogProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const descriptionId = useId();
  const [dirty, setDirty] = useState(false);
  useFormHistory(titleId, !!trackChanges && !!onClose, !!busy, dirty, () => onClose?.(), skipBackRef);

  async function close() {
    if (!busy && (!dirty || await confirmDialog("Buang perubahan yang belum disimpan?"))) onClose?.();
  }

  useEffect(() => {
    const element = dialog.current;
    if (!element || element.open) return;
    if (inline) element.show();
    else element.showModal();
  }, [inline]);

  return <dialog ref={dialog} aria-labelledby={titleId} aria-describedby={description ? descriptionId : undefined}
    className={["dialog", size, inline && "page", className].filter(Boolean).join(" ")}
    onChange={trackChanges ? () => setDirty(true) : undefined}
    onCancel={(event) => { event.preventDefault(); close(); }}
    onClick={closeOnBackdrop ? (event) => { if (event.target === event.currentTarget) close(); } : undefined}>
    <header className="form-header">
      <div><h2 id={titleId}>{title}</h2>{description && <p id={descriptionId} className="muted">{description}</p>}</div>
      {onClose && <button type="button" className="button icon-button" aria-label="Tutup" disabled={busy} onClick={close}><X /></button>}
    </header>
    {children}
  </dialog>;
}
