// Group the digits directly so large amounts and trailing decimal places survive formatting.
export function formatDecimal(value: string): string {
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value);
  if (!match) return value;
  const [, sign, units, fraction] = match;
  return sign + units.replace(/\B(?=(\d{3})+(?!\d))/g, ".") +
    (fraction === undefined ? "" : `,${fraction}`);
}
