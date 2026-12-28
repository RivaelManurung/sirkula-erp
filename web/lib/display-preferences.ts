export const accents = {
  indigo: "Indigo",
  blue: "Biru",
  teal: "Hijau kebiruan",
  emerald: "Hijau zamrud",
  slate: "Abu kebiruan",
  amber: "Kuning tua",
};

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
  accentColor: keyof typeof accents;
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
