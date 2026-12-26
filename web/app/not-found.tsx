import Link from "next/link";

export default function NotFound() {
  return <main className="session-gate" id="konten" tabIndex={-1}>
    <section className="empty"><div>
      <h1>Halaman tidak ditemukan</h1>
      <Link href="/" className="button primary">Kembali ke beranda</Link>
    </div></section>
  </main>;
}
