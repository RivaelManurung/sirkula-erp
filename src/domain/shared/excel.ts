import ExcelJS from "exceljs"

const FORMULA_PREFIX = /^[=+\-@\t\r]/

export function neutralizeFormulaCell(value: unknown): string {
  if (value === null || value === undefined) return ""
  const str = typeof value === "object" ? JSON.stringify(value) : String(value)
  return FORMULA_PREFIX.test(str) ? `'${str}` : str
}

/**
 * ADM-12: Ekspor ke buffer XLSX memakai ExcelJS, aman dari formula injection.
 */
export async function buildExcelBuffer(
  sheetName: string,
  headers: string[],
  rows: unknown[][],
): Promise<Buffer> {
  const wb = new ExcelJS.Workbook()
  wb.creator = "Sirkula ERP"
  wb.created = new Date()
  const ws = wb.addWorksheet(sheetName.slice(0, 31))

  ws.addRow(headers.map(neutralizeFormulaCell))
  ws.getRow(1).font = { bold: true }

  for (const row of rows) {
    ws.addRow(row.map(neutralizeFormulaCell))
  }

  ws.columns.forEach((col, i) => {
    const headerLen = headers[i]?.length ?? 12
    col.width = Math.min(48, Math.max(12, headerLen + 4))
  })

  const arrayBuffer = await wb.xlsx.writeBuffer()
  return Buffer.from(arrayBuffer)
}

/**
 * ADM-11: Parse buffer CSV sederhana (mendukung tanda kutip ganda & BOM UTF-8).
 */
export function parseCsvRows(input: string): { headers: string[]; rows: Record<string, string>[] } {
  const text = input.replace(/^\uFEFF/, "").trim()
  if (!text) return { headers: [], rows: [] }

  const lines: string[][] = []
  let currentRow: string[] = []
  let currentField = ""
  let inQuotes = false

  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    const next = text[i + 1]
    if (inQuotes) {
      if (ch === '"' && next === '"') {
        currentField += '"'
        i++
      } else if (ch === '"') {
        inQuotes = false
      } else {
        currentField += ch
      }
    } else if (ch === '"') {
      inQuotes = true
    } else if (ch === ",") {
      currentRow.push(currentField.trim())
      currentField = ""
    } else if (ch === "\r" && next === "\n") {
      currentRow.push(currentField.trim())
      if (currentRow.some((c) => c !== "")) lines.push(currentRow)
      currentRow = []
      currentField = ""
      i++
    } else if (ch === "\n" || ch === "\r") {
      currentRow.push(currentField.trim())
      if (currentRow.some((c) => c !== "")) lines.push(currentRow)
      currentRow = []
      currentField = ""
    } else {
      currentField += ch
    }
  }
  currentRow.push(currentField.trim())
  if (currentRow.some((c) => c !== "")) lines.push(currentRow)

  if (lines.length === 0) return { headers: [], rows: [] }
  const headers = lines[0].map((h) => h.trim())
  const rows = lines.slice(1).map((cols) => {
    const obj: Record<string, string> = {}
    headers.forEach((h, idx) => {
      obj[h] = (cols[idx] ?? "").trim()
    })
    return obj
  })

  return { headers, rows }
}

/**
 * ADM-11: Parse buffer XLSX memakai ExcelJS menjadi baris string murni (tanpa konversi float).
 */
export async function parseExcelBuffer(
  buffer: Buffer,
): Promise<{ headers: string[]; rows: Record<string, string>[] }> {
  const wb = new ExcelJS.Workbook()
  await wb.xlsx.load(buffer as unknown as ArrayBuffer)
  const ws = wb.worksheets[0]
  if (!ws) return { headers: [], rows: [] }

  const headers: string[] = []
  const rows: Record<string, string>[] = []

  ws.eachRow({ includeEmpty: false }, (row, rowNumber) => {
    const values: string[] = []
    const maxCol = Math.max(headers.length, row.cellCount)
    for (let c = 1; c <= maxCol; c++) {
      const cell = row.getCell(c)
      const val = cell.text ?? (cell.value !== null && cell.value !== undefined ? String(cell.value) : "")
      values.push(val.trim())
    }

    if (rowNumber === 1) {
      headers.push(...values)
    } else if (values.some((v) => v !== "")) {
      const obj: Record<string, string> = {}
      headers.forEach((h, idx) => {
        if (h) obj[h] = values[idx] ?? ""
      })
      rows.push(obj)
    }
  })

  return { headers, rows }
}
