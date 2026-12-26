import { FileQuestion } from "lucide-react"
import Link from "next/link"
import { Button } from "@/components/ui/button"

export default function NotFound() {
  return (
    <div className="panel empty-state">
      <FileQuestion />
      <h1>Halaman tidak ditemukan</h1>
      <p>Periksa alamat halaman atau kembali ke ringkasan.</p>
      <Button asChild><Link href="/">Kembali ke ringkasan</Link></Button>
    </div>
  )
}
