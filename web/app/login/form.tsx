"use client";

import { useState } from "react";
import { ArrowRight, Eye, EyeOff } from "lucide-react";
import { api } from "@/lib/api";

export function LoginForm() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [reveal, setReveal] = useState(false);
  return (
    <form onSubmit={async (event) => {
      event.preventDefault();
      const fields = new FormData(event.currentTarget);
      setError("");
      setBusy(true);
      try {
        await api("/auth/login", {
          method: "POST",
          body: JSON.stringify({ email: String(fields.get("email")).trim(), password: fields.get("password") }),
        });
        window.location.replace("/");
      } catch (failure) {
        setError((failure as Error).message);
        setBusy(false);
      }
    }}>
      {error && <p className="form-message" role="alert">{error}</p>}
      <label className="form-field">Email
        <input name="email" type="email" autoComplete="username" required placeholder="nama@perusahaan.id" />
      </label>
      <div className="form-field">
        <label htmlFor="login-password">Kata sandi</label>
        <div className="password-field">
          <input id="login-password" name="password" type={reveal ? "text" : "password"} autoComplete="current-password" required />
          <button type="button" className="button icon-button ghost" aria-pressed={reveal}
            aria-label="Tampilkan kata sandi" title={reveal ? "Sembunyikan kata sandi" : "Tampilkan kata sandi"}
            onClick={() => setReveal(!reveal)}>
            {reveal ? <EyeOff /> : <Eye />}
          </button>
        </div>
      </div>
      <button className="button primary" disabled={busy}>{busy ? "Memproses…" : "Masuk"} <ArrowRight /></button>
    </form>
  );
}
