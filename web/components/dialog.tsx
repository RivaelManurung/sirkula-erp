"use client";

import { useEffect, useId, useRef, type ReactNode } from "react";
import { X } from "lucide-react";

type DialogProps = {
  title: ReactNode;
  description?: string;
  children: ReactNode;
  /** Tanpa onClose, dialog hanya bisa ditutup lewat tombol di isinya (misalnya rahasia sekali tampil). */
  onClose?: () => void;
  /** Sedang menyimpan: tombol tutup dan Esc dinonaktifkan. */
  busy?: boolean;
  size?: "full";
  className?: string;
  /** Tampil menyatu dengan halaman, bukan melayang di atasnya. */
  inline?: boolean;
  closeOnBackdrop?: boolean;
};

/** Satu-satunya kerangka modal: posisi, judul, tombol tutup, Esc, dan klik latar diatur di sini. */
export function Dialog({ title, description, children, onClose, busy, size, className, inline, closeOnBackdrop }: DialogProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const descriptionId = useId();

  useEffect(() => {
    const element = dialog.current;
    if (!element || element.open) return;
    if (inline) element.show();
    else element.showModal();
  }, [inline]);

  return <dialog ref={dialog} aria-labelledby={titleId} aria-describedby={description ? descriptionId : undefined}
    className={["dialog", size, inline && "page", className].filter(Boolean).join(" ")}
    onCancel={(event) => { event.preventDefault(); if (!busy) onClose?.(); }}
    onClick={closeOnBackdrop ? (event) => { if (event.target === event.currentTarget && !busy) onClose?.(); } : undefined}>
    <header className="form-header">
      <div><h2 id={titleId}>{title}</h2>{description && <p id={descriptionId} className="muted">{description}</p>}</div>
      {onClose && <button type="button" className="button icon-button" aria-label="Tutup" disabled={busy} onClick={onClose}><X /></button>}
    </header>
    {children}
  </dialog>;
}
