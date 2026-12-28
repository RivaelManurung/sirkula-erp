"use client";

import { Dialog } from "@/components/dialog";
import { useState } from "react";
import { Copy } from "lucide-react";

/** Menampilkan rahasia satu kali; nilainya tidak bisa dibaca lagi setelah ditutup. */
export function SecretDialog({ title, secret, onClose }: { title: string; secret: string; onClose: () => void }) {
  const [copied, setCopied] = useState("");
  return <Dialog title={title} description="Salin sekarang. Nilai ini hanya ditampilkan sekali.">
    <div className="form-fields">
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
  </Dialog>;
}
