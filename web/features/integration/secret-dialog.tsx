"use client";

import { useState } from "react";
import { Copy } from "lucide-react";

/** Menampilkan rahasia satu kali; nilainya tidak bisa dibaca lagi setelah ditutup. */
export function SecretDialog({ title, secret, onClose }: { title: string; secret: string; onClose: () => void }) {
  const [copied, setCopied] = useState("");
  return <dialog className="dialog" ref={(node) => { if (node && !node.open) node.showModal(); }} aria-label={title}
    onCancel={(event) => event.preventDefault()}>
    <header className="form-header"><h2>{title}</h2></header>
    <div className="form-fields">
      <p className="wide">Salin sekarang. Nilai ini hanya ditampilkan sekali.</p>
      <label className="form-field wide"><span>Rahasia</span>
        <input readOnly value={secret} onFocus={(event) => event.currentTarget.select()} />
      </label>
      {copied && <p className="muted wide" role="status">{copied}</p>}
    </div>
    <footer className="form-footer">
      <button type="button" className="button outline" onClick={() => navigator.clipboard.writeText(secret)
        .then(() => setCopied("Tersalin."), () => setCopied("Gagal menyalin; pilih teks lalu salin manual."))}><Copy /> Salin</button>
      <button type="button" className="button primary" onClick={onClose}>Sudah disimpan</button>
    </footer>
  </dialog>;
}
