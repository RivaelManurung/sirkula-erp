export const accents = {
  indigo: "Indigo",
  blue: "Biru",
  teal: "Hijau kebiruan",
  emerald: "Hijau zamrud",
  slate: "Abu kebiruan",
  amber: "Kuning tua",
};

/** Teks di atas warna aksen: gelap untuk warna terang, putih untuk warna tua. */
export function onAccent(hex: string) {
  const [r, g, b] = [1, 3, 5].map((at) => {
    const channel = parseInt(hex.slice(at, at + 2), 16) / 255;
    return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.179 ? "#000" : "#fff";
}

export const densities = { compact: "Ringkas", normal: "Normal", comfortable: "Longgar" };

export const dashboardCards = {
  sales: "Penjualan bersih",
  grossProfit: "Laba kotor",
  cashBankBalance: "Saldo kas dan bank",
  receivables: "Piutang",
  payables: "Utang",
  monthlyTrend: "Penjualan dan pembelian bulanan",
  arAging: "Umur piutang",
  topItems: "Barang terlaris",
  topCustomers: "Pelanggan terbesar",
  queues: "Antrean kerja",
};

export type CompanyPreferences = {
  /** Nama preset atau kode #rrggbb. */
  accentColor: string;
  allowedAccentColors: (keyof typeof accents)[];
  hasLogo: boolean;
  logoUrl: string | null;
  logoMimeType: string | null;
  logoUpdatedAt: string | null;
};

export type UserPreferences = {
  tableDensity: keyof typeof densities;
  hiddenDashboardCards: string[];
};

export function companyLogo(company?: CompanyPreferences) {
  if (company?.hasLogo && company.logoUrl) {
    return `${company.logoUrl}?v=${encodeURIComponent(company.logoUpdatedAt ?? "")}`;
  }
}
