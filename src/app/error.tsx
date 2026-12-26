"use client"

import { Button } from "@/components/ui/button"

export default function ErrorPage({
  error,
  reset,
}: {
  error: Error & { digest?: string }
  reset: () => void
}) {
  return (
    <div className="panel p-6 grid gap-3 max-w-lg">
      <h1 className="text-base font-semibold">Terjadi kesalahan</h1>
      <p className="text-xs text-muted-foreground">
        {error.message || "Gagal memuat halaman. Silakan coba lagi."}
      </p>
      <div>
        <Button variant="outline" onClick={() => reset()}>
          Muat ulang
        </Button>
      </div>
    </div>
  )
}
