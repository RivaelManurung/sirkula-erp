"use client";

import { useState } from "react";
import { ArrowRight } from "lucide-react";
import { api } from "@/lib/api";

export function LoginForm() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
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
      <label className="form-field">Kata sandi
        <input name="password" type="password" autoComplete="current-password" required />
      </label>
      <button className="button primary" disabled={busy}>{busy ? "Memproses…" : "Masuk"} <ArrowRight /></button>
    </form>
  );
}
