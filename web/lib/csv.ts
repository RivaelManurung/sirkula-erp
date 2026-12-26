/** CSV memakai koma sebagai pemisah. Nilai berisi koma, kutip, atau baris baru boleh dikutip. */
export function readCsv(input: string, delimiter = ","): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  let closed = false;
  const text = input.replace(/^\uFEFF/, "");
  for (let index = 0; index < text.length; index++) {
    const char = text[index];
    if (quoted) {
      if (char === '"' && text[index + 1] === '"') {
        cell += '"';
        index++;
      } else if (char === '"') {
        quoted = false;
        closed = true;
      } else {
        cell += char;
      }
      continue;
    }
    if (char === delimiter || char === "\n" || char === "\r") {
      row.push(cell.trim());
      cell = "";
      closed = false;
      if (char !== delimiter) {
        if (char === "\r" && text[index + 1] === "\n") index++;
        if (row.some(Boolean)) rows.push(row);
        row = [];
      }
      continue;
    }
    if (closed || (char === '"' && cell !== "")) throw new Error("Periksa penempatan tanda kutip pada CSV.");
    if (char === '"') quoted = true;
    else cell += char;
  }
  if (quoted) throw new Error("Ada tanda kutip CSV yang belum ditutup.");
  row.push(cell.trim());
  if (row.some(Boolean)) rows.push(row);
  return rows;
}

