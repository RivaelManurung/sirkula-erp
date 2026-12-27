export function validateTaxIds(values: Record<string, unknown>) {
  const expected = [
    { key: "npwp", label: "NPWP", lengths: [15, 16] },
    { key: "nik", label: "NIK", lengths: [16] },
    { key: "nitku", label: "NITKU", lengths: [22] },
  ];
  for (const { key, label, lengths } of expected) {
    const value = String(values[key] ?? "").trim();
    if (value && (!/^[0-9. -]+$/.test(value) || !lengths.includes(value.replace(/[. -]/g, "").length))) {
      throw new Error(`${label} harus terdiri dari ${lengths.join(" atau ")} digit angka.`);
    }
  }
  return values;
}
