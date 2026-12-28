import type { ReactNode } from "react";

/**
 * Ikon modul buatan sendiri: kisi 24, garis 1.7, sudut bulat, dengan satu bidang
 * warna lembut (currentColor) sebagai ciri. Jangan ganti dengan ikon pustaka.
 */
function icon(tint: ReactNode, lines: ReactNode) {
  return function ModuleIcon({ className }: { className?: string }) {
    return <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className}>
      <g fill="currentColor" fillOpacity=".18" stroke="none">{tint}</g>
      {lines}
    </svg>;
  };
}

export const moduleIcons = {
  "Ruang kerja": icon(<rect x="13" y="4" width="7" height="7" rx="2" />,
    <><rect x="4" y="4" width="7" height="7" rx="2" /><rect x="13" y="4" width="7" height="7" rx="2" /><rect x="4" y="13" width="7" height="7" rx="2" /><rect x="13" y="13" width="7" height="7" rx="2" /></>),
  // Nota bergerigi.
  Penjualan: icon(<path d="M6 3h12v18l-3-2-3 2-3-2-3 2z" />,
    <><path d="M6 3h12v18l-3-2-3 2-3-2-3 2z" /><path d="M9 8h6M9 12h6" /></>),
  // Gelembung percakapan dengan pelanggan.
  CRM: icon(<path d="M4 5h11v8H8l-4 3z" />,
    <><path d="M4 5h11v8H8l-4 3z" /><path d="M18 9h2v10l-3.5-2.5H10V16" /></>),
  // Rak gudang.
  Persediaan: icon(<><rect x="6" y="6" width="5" height="5" /><rect x="13" y="13" width="5" height="5" /></>,
    <><path d="M3 3v18M21 3v18M3 11h18M3 18h18" /><rect x="6" y="6" width="5" height="5" /><rect x="13" y="13" width="5" height="5" /></>),
  // Roda gigi di atas ban berjalan.
  Produksi: icon(<circle cx="12" cy="9" r="5" />,
    <><circle cx="12" cy="9" r="5" /><circle cx="12" cy="9" r="1.5" /><path d="M12 2v2M12 14v2M5 9h2M17 9h2" /><rect x="3" y="18" width="18" height="3" rx="1.5" /></>),
  // Truk pengiriman pemasok.
  Pembelian: icon(<path d="M3 6h11v10H3z" />,
    <><path d="M3 6h11v10H3zM14 10h4l3 3v3h-7" /><circle cx="7" cy="18" r="2" /><circle cx="17" cy="18" r="2" /></>),
  // Buku alamat.
  Kontak: icon(<rect x="6" y="3" width="14" height="18" rx="2.5" />,
    <><rect x="6" y="3" width="14" height="18" rx="2.5" /><path d="M3 8h3M3 16h3" /><circle cx="13" cy="10" r="2.5" /><path d="M9 17c.8-2 2.2-3 4-3s3.2 1 4 3" /></>),
  // Dompet.
  Keuangan: icon(<path d="M14 11h7v5h-7a2.5 2.5 0 0 1 0-5z" />,
    <><path d="M18 7V5a1.5 1.5 0 0 0-2-1.4L4.5 7" /><rect x="3" y="7" width="18" height="13" rx="2.5" /><path d="M21 11h-7a2.5 2.5 0 0 0 0 5h7" /></>),
  // Stempel.
  Pajak: icon(<path d="M5 14h14v3H5z" />,
    <><path d="M9.5 10c0-1.5-1-2.5-1-4a3.5 3.5 0 0 1 7 0c0 1.5-1 2.5-1 4v1h3a1.5 1.5 0 0 1 1.5 1.5V17H5v-4.5A1.5 1.5 0 0 1 6.500 11h3zM5 21h14" /></>),
  // Kartu karyawan.
  SDM: icon(<rect x="4" y="6" width="16" height="15" rx="2.5" />,
    <><rect x="4" y="6" width="16" height="15" rx="2.5" /><path d="M10 3h4v5h-4z" /><circle cx="12" cy="12.5" r="2" /><path d="M8.500 18c.6-1.700 1.900-2.500 3.500-2.500s2.900.8 3.500 2.500" /></>),
  // Penggeser pengaturan.
  Pengaturan: icon(<><circle cx="9" cy="7" r="3" /><circle cx="15" cy="17" r="3" /></>,
    <><path d="M3 7h3M12 7h9M3 17h9M18 17h3" /><circle cx="9" cy="7" r="3" /><circle cx="15" cy="17" r="3" /></>),
};

export type ModuleTitle = keyof typeof moduleIcons;
