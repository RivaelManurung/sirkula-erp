// Group the digits directly so large amounts and trailing decimal places survive formatting.
export function formatDecimal(value: string): string {
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value);
  if (!match) return value;
  const [, sign, units, fraction] = match;
  return sign + units.replace(/\B(?=(\d{3})+(?!\d))/g, ".") +
    (fraction === undefined ? "" : `,${fraction}`);
}

export const idrInputHint = "Contoh: 150.000,50. Gunakan koma untuk desimal.";
export const idrInputError = "Masukkan nominal rupiah antara 0 dan 999.999.999.999.999.999,99 dengan maksimal dua angka desimal.";

export function parseIdrAmount(input: string): string | null {
  const match = /^(0|[1-9][0-9]*|[1-9][0-9]{0,2}(?:\.[0-9]{3})+)(?:,([0-9]{1,2}))?$/.exec(input.trim());
  if (!match) return null;
  const units = match[1].replaceAll(".", "");
  if (units.length > 18) return null;
  return `${units}.${(match[2] ?? "").padEnd(2, "0")}`;
}
