"use client"

import { Layers3 } from "lucide-react"
import { useRouter } from "next/navigation"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"

export function LoginForm() {
  const router = useRouter()
  const [email, setEmail] = useState("")
  const [password, setPassword] = useState("")
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    setLoading(true)
    try {
      const res = await fetch("/api/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email, password }),
      })
      const data = await res.json().catch(() => ({}))
      if (!res.ok) {
        setError(data.error ?? "Gagal masuk. Periksa email dan kata sandi.")
        return
      }
      router.push("/")
      router.refresh()
    } catch {
      setError("Tidak dapat menghubungi server.")
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="min-h-dvh grid place-items-center bg-[var(--canvas)] p-4">
      <div className="panel w-full max-w-sm p-6">
        <div className="flex items-center gap-2.5 mb-5">
          <span className="brand-mark"><Layers3 size={20} strokeWidth={2.2} /></span>
          <div>
            <div className="text-lg font-bold tracking-tight">sirkula<span className="brand-period">.</span></div>
            <p className="text-xs text-muted-foreground">ERP Distribusi · Self-hosted</p>
          </div>
        </div>
        <h1 className="text-base font-semibold mb-1">Masuk ke ruang kerja</h1>
        <p className="text-xs text-muted-foreground mb-4">Gunakan akun yang dibuat oleh Admin Sistem.</p>
        {error && (
          <div role="alert" className="mb-3 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
            {error}
          </div>
        )}
        <form onSubmit={onSubmit} className="grid gap-3">
          <label className="grid gap-1">
            <span className="text-xs font-medium">Email</span>
            <Input
              type="email"
              required
              autoComplete="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="nama@perusahaan.local"
            />
          </label>
          <label className="grid gap-1">
            <span className="text-xs font-medium">Kata sandi</span>
            <Input
              type="password"
              required
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="••••••••"
            />
          </label>
          <Button type="submit" disabled={loading} className="primary-action mt-1 h-9">
            {loading ? "Memeriksa…" : "Masuk"}
          </Button>
        </form>
      </div>
    </div>
  )
}
