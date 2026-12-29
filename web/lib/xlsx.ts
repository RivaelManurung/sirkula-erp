/** Penulis .xlsx satu lembar tanpa pustaka. Angka ditulis apa adanya dari string desimal, tidak lewat float. */
export type SheetColumn = { label: string; numeric?: boolean };

const encoder = new TextEncoder();
const escapeXml = (value: string) => value.replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/g, "")
  .replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");

function columnName(index: number): string {
  return index < 26 ? String.fromCharCode(65 + index) : columnName(Math.floor(index / 26) - 1) + columnName(index % 26);
}

// Urutan gaya di styles.xml.
const style = { header: 1, date: 2, integer: 3, money: 4, decimal: 5, title: 6 };

function cell(ref: string, value: string, numeric?: boolean) {
  const date = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (date) {
    const serial = (Date.UTC(+date[1], +date[2] - 1, +date[3]) - Date.UTC(1899, 11, 30)) / 86400000;
    return { xml: `<c r="${ref}" s="${style.date}"><v>${serial}</v></c>`, width: 10 };
  }
  const number = numeric ? /^-?(\d+)(?:\.(\d+))?$/.exec(value) : null;
  // Di atas 15 digit Excel membulatkan, jadi tetap ditulis sebagai teks.
  if (number && (number[1] + (number[2] ?? "").replace(/0+$/, "")).length <= 15) {
    const fraction = (number[2] ?? "").replace(/0+$/, "").length;
    const format = fraction > 2 ? style.decimal : fraction || number[2]?.length === 2 ? style.money : style.integer;
    const whole = number[1].length;
    return { xml: `<c r="${ref}" s="${format}"><v>${value}</v></c>`, width: whole + Math.floor((whole - 1) / 3) + (fraction ? fraction + 1 : 3) };
  }
  return { xml: `<c r="${ref}" t="inlineStr"><is><t xml:space="preserve">${escapeXml(value)}</t></is></c>`, width: value.length };
}

/** Baris di atas tabel: judul tebal lalu saringan yang dipakai. */
export type SheetInfo = { title: string; filters?: [string, string][] };

function sheetXml(columns: SheetColumn[], rows: string[][], info?: SheetInfo) {
  const text = (ref: string, value: string, format = 0) => `<c r="${ref}" t="inlineStr" s="${format}"><is><t>${escapeXml(value)}</t></is></c>`;
  const above = info ? [`${text("A1", info.title, style.title)}`, ...(info.filters ?? []).map(([label, value], index) =>
    text(`A${index + 2}`, label, style.header) + text(`B${index + 2}`, value)), ""] : [];
  const top = above.length + 1;
  const widths = columns.map((column) => column.label.length + 3);
  const header = columns.map((column, index) =>
    text(`${columnName(index)}${top}`, column.label, style.header)).join("");
  const body = rows.map((row, line) => `<row r="${top + line + 1}">${columns.map((column, index) => {
    const next = cell(`${columnName(index)}${top + line + 1}`, row[index] ?? "", column.numeric);
    widths[index] = Math.max(widths[index], next.width);
    return next.xml;
  }).join("")}</row>`).join("");
  const cols = widths.map((width, index) =>
    `<col min="${index + 1}" max="${index + 1}" width="${Math.min(width + 2, 60)}" customWidth="1"/>`).join("");
  return `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetViews><sheetView workbookViewId="0"><pane ySplit="${top}" topLeftCell="A${top + 1}" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>${cols}</cols><sheetData>${above.map((cells, index) => `<row r="${index + 1}">${cells}</row>`).join("")}<row r="${top}">${header}</row>${body}</sheetData><autoFilter ref="A${top}:${columnName(columns.length - 1)}${top + rows.length}"/></worksheet>`;
}

const main = "http://schemas.openxmlformats.org";
const office = "application/vnd.openxmlformats-officedocument";
const styles = `<styleSheet xmlns="${main}/spreadsheetml/2006/main"><numFmts count="3"><numFmt numFmtId="164" formatCode="dd-mm-yyyy"/><numFmt numFmtId="165" formatCode="#,##0.00"/><numFmt numFmtId="166" formatCode="#,##0.0#####"/></numFmts><fonts count="3"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="14"/><name val="Calibri"/></font></fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFF0EEF8"/></patternFill></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="7"><xf/><xf fontId="1" fillId="2" applyFont="1" applyFill="1"/><xf numFmtId="164" applyNumberFormat="1"/><xf numFmtId="3" applyNumberFormat="1"/><xf numFmtId="165" applyNumberFormat="1"/><xf numFmtId="166" applyNumberFormat="1"/><xf fontId="2" applyFont="1"/></cellXfs></styleSheet>`;

const crcTable = Array.from({ length: 256 }, (_, index) => {
  let value = index;
  for (let bit = 0; bit < 8; bit++) value = value & 1 ? 0xedb88320 ^ (value >>> 1) : value >>> 1;
  return value >>> 0;
});

function crc32(data: Uint8Array) {
  let crc = 0xffffffff;
  for (const byte of data) crc = crcTable[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

/** Arsip ZIP tanpa kompresi: cukup untuk .xlsx. */
function zip(files: [string, string][]) {
  const parts: Uint8Array[] = [];
  const directory: Uint8Array[] = [];
  let offset = 0;
  const record = (size: number, fields: [number, number, 2 | 4][]) => {
    const bytes = new Uint8Array(size);
    const view = new DataView(bytes.buffer);
    for (const [at, value, width] of fields) width === 2 ? view.setUint16(at, value, true) : view.setUint32(at, value, true);
    return bytes;
  };
  for (const [name, text] of files) {
    const path = encoder.encode(name);
    const data = encoder.encode(text);
    const crc = crc32(data);
    const local = record(30, [[0, 0x04034b50, 4], [4, 20, 2], [6, 0x0800, 2], [12, 0x21, 2], [14, crc, 4], [18, data.length, 4], [22, data.length, 4], [26, path.length, 2]]);
    directory.push(record(46, [[0, 0x02014b50, 4], [4, 20, 2], [6, 20, 2], [8, 0x0800, 2], [14, 0x21, 2], [16, crc, 4], [20, data.length, 4], [24, data.length, 4], [28, path.length, 2], [42, offset, 4]]), path);
    parts.push(local, path, data);
    offset += local.length + path.length + data.length;
  }
  const size = directory.reduce((total, part) => total + part.length, 0);
  const end = record(22, [[0, 0x06054b50, 4], [8, files.length, 2], [10, files.length, 2], [12, size, 4], [16, offset, 4]]);
  const all = [...parts, ...directory, end];
  const output = new Uint8Array(all.reduce((total, part) => total + part.length, 0));
  all.reduce((at, part) => { output.set(part, at); return at + part.length; }, 0);
  return output;
}

export function workbook(columns: SheetColumn[], rows: string[][], info?: SheetInfo) {
  const xml = (text: string) => `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>${text}`;
  const relation = (id: number, type: string, target: string) =>
    `<Relationship Id="rId${id}" Type="${main}/officeDocument/2006/relationships/${type}" Target="${target}"/>`;
  const relations = (body: string) => xml(`<Relationships xmlns="${main}/package/2006/relationships">${body}</Relationships>`);
  return zip([
    ["[Content_Types].xml", xml(`<Types xmlns="${main}/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="${office}.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="${office}.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="${office}.spreadsheetml.styles+xml"/></Types>`)],
    ["_rels/.rels", relations(relation(1, "officeDocument", "xl/workbook.xml"))],
    ["xl/workbook.xml", xml(`<workbook xmlns="${main}/spreadsheetml/2006/main" xmlns:r="${main}/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`)],
    ["xl/_rels/workbook.xml.rels", relations(relation(1, "worksheet", "worksheets/sheet1.xml") + relation(2, "styles", "styles.xml"))],
    ["xl/styles.xml", xml(styles)],
    ["xl/worksheets/sheet1.xml", xml(sheetXml(columns, rows, info))],
  ]);
}
