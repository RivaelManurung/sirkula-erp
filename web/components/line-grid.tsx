"use client";

import { useRef, type ClipboardEvent, type KeyboardEvent } from "react";
import { Plus, Trash2 } from "lucide-react";
import {
  calculateLineAmounts,
  formatDecimal, groupTyping,
  isZeroDecimal,
  parseIdrAmount,
  parseIdrQty,
  validateDiscountPercent,
} from "@/lib/decimal";
import type { Option } from "./filter-bar";
import "./line-grid.css";
import { Select } from "@/components/select";

export type TrackingAllocation = {
  label: string;
  qty: string;
  batchCode?: string;
  serialNo?: string;
  expiryDate?: string;
};

export type GridLine = {
  id: string;
  itemCode: string;
  itemName: string;
  qty: string;
  unit: string;
  price: string;
  discountPercent: string;
  taxCode: string;
  taxRate?: string;
  taxInclusive?: boolean;
  tracked?: boolean;
  allocations?: TrackingAllocation[];
  error?: string;
  fieldErrors?: Partial<Record<GridEditableField, string>>;
};

export type GridEditableField = "itemCode" | "qty" | "unit" | "price" | "discountPercent" | "taxCode";

export function createEmptyGridLine(): GridLine {
  return {
    id: crypto.randomUUID(),
    itemCode: "",
    itemName: "",
    qty: "",
    unit: "",
    price: "",
    discountPercent: "0",
    taxCode: "",
  };
}

export function parseGridPasteText(text: string): string[][] {
  return text
    .replace(/\r\n/g, "\n")
    .replace(/\r/g, "\n")
    .split("\n")
    .filter((line) => line.length > 0)
    .map((line) => line.split("\t").map((cell) => cell.trim()));
}

function isBlankLine(line: GridLine): boolean {
  return !line.itemCode.trim() && !line.itemName.trim() && !line.qty.trim() && !line.price.trim();
}

export function LineGrid({
  lines,
  onChange,
  readOnly = false,
  hideCost = false,
  taxOptions = [],
  unitOptions = [],
  itemOptions = [],
  onEditTracking,
  onPasteRows,
  ariaLabel = "Grid baris dokumen",
}: {
  lines: GridLine[];
  onChange: (next: GridLine[]) => void;
  readOnly?: boolean;
  hideCost?: boolean;
  taxOptions?: { value: string; label: string; rate?: string; inclusive?: boolean }[];
  unitOptions?: Option[];
  itemOptions?: { code: string; name: string; unit?: string; price?: string; tracked?: boolean }[];
  onEditTracking?: (line: GridLine, index: number) => void;
  onPasteRows?: (startIndex: number, startField: GridEditableField, rows: string[][]) => void;
  ariaLabel?: string;
}) {
  const tableRef = useRef<HTMLTableElement>(null);
  const editableFields: GridEditableField[] = hideCost
    ? ["itemCode", "qty", "unit", "taxCode"]
    : ["itemCode", "qty", "unit", "price", "discountPercent", "taxCode"];
  const colSpan = editableFields.length + (hideCost ? 1 : 2) + (readOnly ? 0 : 1);

  const visibleLines = readOnly || lines.length === 0 || !isBlankLine(lines[lines.length - 1])
    ? (readOnly ? lines : [...lines, createEmptyGridLine()])
    : lines;

  function focusCell(rowIndex: number, field: GridEditableField) {
    window.requestAnimationFrame(() => {
      const selector = `[data-grid-row="${rowIndex}"][data-grid-field="${field}"]`;
      tableRef.current?.querySelector<HTMLElement>(selector)?.focus();
    });
  }

  function updateLine(index: number, patch: Partial<GridLine>) {
    const base = visibleLines.map((line, i) => (i === index ? { ...line, ...patch } : line));
    const trimmed = base.filter((line, i) => i < base.length - 1 || !isBlankLine(line));
    onChange(trimmed);
  }

  function removeLine(index: number) {
    const next = visibleLines.filter((_, i) => i !== index && !(i === visibleLines.length - 1 && isBlankLine(visibleLines[i])));
    onChange(next);
    if (next.length > 0) focusCell(Math.min(index, next.length - 1), "itemCode");
  }

  function addRowAndFocus() {
    const next = [...lines, createEmptyGridLine()];
    onChange(next);
    focusCell(next.length - 1, "itemCode");
  }

  function handleItemChange(index: number, value: string) {
    const match = itemOptions.find(
      (item) => item.code.toLocaleLowerCase("id") === value.trim().toLocaleLowerCase("id") ||
        item.name.toLocaleLowerCase("id") === value.trim().toLocaleLowerCase("id"),
    );
    if (match) {
      updateLine(index, {
        itemCode: match.code,
        itemName: match.name,
        unit: match.unit ?? visibleLines[index].unit,
        price: !hideCost && match.price ? match.price : visibleLines[index].price,
        tracked: match.tracked ?? visibleLines[index].tracked,
      });
    } else {
      updateLine(index, { itemCode: value, itemName: "" });
    }
  }

  function handleKeyDown(event: KeyboardEvent<HTMLElement>, rowIndex: number, field: GridEditableField) {
    if (readOnly) return;
    const fieldIndex = editableFields.indexOf(field);

    if (event.key === "Escape") {
      event.currentTarget.blur();
      return;
    }

    if ((event.ctrlKey || event.metaKey) && (event.key === "Delete" || event.key === "Backspace")) {
      if (rowIndex < visibleLines.length - 1 || !isBlankLine(visibleLines[rowIndex])) {
        event.preventDefault();
        removeLine(rowIndex);
      }
      return;
    }

    if (event.altKey && event.key === "ArrowDown" && rowIndex > 0) {
      event.preventDefault();
      const above = visibleLines[rowIndex - 1];
      updateLine(rowIndex, { [field]: above[field] });
      return;
    }

    if (!event.ctrlKey && !event.metaKey && !event.altKey && event.key === "ArrowDown") {
      if (event.currentTarget.tagName === "SELECT") return;
      if (rowIndex + 1 < visibleLines.length) {
        event.preventDefault();
        focusCell(rowIndex + 1, field);
      }
      return;
    }

    if (!event.ctrlKey && !event.metaKey && !event.altKey && event.key === "ArrowUp") {
      if (event.currentTarget.tagName === "SELECT") return;
      if (rowIndex > 0) {
        event.preventDefault();
        focusCell(rowIndex - 1, field);
      }
      return;
    }

    if (event.key === "Enter" && !event.ctrlKey && !event.metaKey && !event.altKey) {
      event.preventDefault();
      if (event.shiftKey) {
        if (fieldIndex > 0) focusCell(rowIndex, editableFields[fieldIndex - 1]);
        else if (rowIndex > 0) focusCell(rowIndex - 1, editableFields[editableFields.length - 1]);
      } else {
        if (fieldIndex + 1 < editableFields.length) focusCell(rowIndex, editableFields[fieldIndex + 1]);
        else if (rowIndex + 1 < visibleLines.length) focusCell(rowIndex + 1, editableFields[0]);
        else addRowAndFocus();
      }
    }
  }

  function handlePaste(event: ClipboardEvent<HTMLElement>, rowIndex: number, field: GridEditableField) {
    if (readOnly) return;
    const text = event.clipboardData.getData("text/plain");
    if (!text.includes("\t") && !text.includes("\n")) return;
    event.preventDefault();
    const parsed = parseGridPasteText(text);
    if (onPasteRows) {
      onPasteRows(rowIndex, field, parsed);
      return;
    }
    const startCol = editableFields.indexOf(field);
    const next = [...visibleLines];
    for (let r = 0; r < parsed.length; r++) {
      const targetIndex = rowIndex + r;
      while (next.length <= targetIndex) next.push(createEmptyGridLine());
      const row = { ...next[targetIndex] };
      for (let c = 0; c < parsed[r].length; c++) {
        const targetField = editableFields[startCol + c];
        if (!targetField) break;
        const cell = parsed[r][c];
        if (targetField === "price") row.price = parseIdrAmount(cell) ?? cell;
        else if (targetField === "qty") row.qty = parseIdrQty(cell) ?? cell;
        else row[targetField] = cell;
      }
      next[targetIndex] = row;
    }
    onChange(next.filter((line) => !isBlankLine(line)));
  }

  const listId = "line-grid-items";
  const unitListId = "line-grid-units";

  return (
    <div className="line-grid-section">
      {itemOptions.length > 0 && (
        <datalist id={listId}>
          {itemOptions.map((item) => (
            <option key={item.code} value={item.code}>{item.name}</option>
          ))}
        </datalist>
      )}
      {unitOptions.length > 0 && (
        <datalist id={unitListId}>
          {unitOptions.map((unit) => (
            <option key={unit.value} value={unit.value}>{unit.label}</option>
          ))}
        </datalist>
      )}
      <div className="line-grid-wrap">
        <table ref={tableRef} className="line-grid" role="grid" aria-label={ariaLabel}>
          <thead>
            <tr role="row">
              <th scope="col" role="columnheader" className="col-index">#</th>
              <th scope="col" role="columnheader" className="col-item">Barang</th>
              <th scope="col" role="columnheader" className="col-qty numeric">Jumlah</th>
              <th scope="col" role="columnheader" className="col-unit">Satuan</th>
              {!hideCost && <th scope="col" role="columnheader" className="col-price numeric">Harga</th>}
              {!hideCost && <th scope="col" role="columnheader" className="col-discount numeric">Diskon %</th>}
              <th scope="col" role="columnheader" className="col-tax">Pajak</th>
              {!hideCost && <th scope="col" role="columnheader" className="col-subtotal numeric">Subtotal</th>}
              {!readOnly && <th scope="col" role="columnheader" className="col-remove" aria-label="Hapus baris" />}
            </tr>
          </thead>
          <tbody>
            {visibleLines.map((line, index) => {
              const blank = isBlankLine(line);
              const amounts = calculateLineAmounts({
                qty: line.qty || "0",
                price: line.price || "0",
                discountPercent: line.discountPercent || "0",
              });
              const hasAllocations = Boolean(line.tracked || (line.allocations && line.allocations.length > 0));
              const allocationSummary = line.allocations?.length
                ? line.allocations.map((a) => `${a.label} ${formatDecimal(a.qty)}`).join(" · ")
                : "Belum dialokasikan";

              return (
                <FragmentRow key={line.id}>
                  <tr role="row" className={line.error ? "row-has-error" : undefined}>
                    <td role="gridcell" className="col-index">{blank && !readOnly ? "" : index + 1}</td>
                    <td role="gridcell" className="col-item">
                      {readOnly ? (
                        <span>{line.itemCode}{line.itemName ? ` — ${line.itemName}` : ""}</span>
                      ) : (
                        <input
                          className="grid-input"
                          list={itemOptions.length > 0 ? listId : undefined}
                          data-grid-row={index}
                          data-grid-field="itemCode"
                          aria-label={`Barang baris ${index + 1}`}
                          aria-invalid={Boolean(line.fieldErrors?.itemCode)}
                          placeholder="Ketik SKU, nama, atau scan…"
                          value={line.itemCode}
                          onChange={(e) => handleItemChange(index, e.target.value)}
                          onKeyDown={(e) => handleKeyDown(e, index, "itemCode")}
                          onPaste={(e) => handlePaste(e, index, "itemCode")}
                        />
                      )}
                    </td>
                    <td role="gridcell" className="col-qty">
                      {readOnly ? (
                        <span className="numeric">{line.qty ? formatDecimal(line.qty) : "—"}</span>
                      ) : (
                        <input
                          className="grid-input numeric"
                          inputMode="decimal"
                          data-grid-row={index}
                          data-grid-field="qty"
                          aria-label={`Jumlah baris ${index + 1}`}
                          aria-invalid={Boolean(line.fieldErrors?.qty)}
                          placeholder="0"
                          value={line.qty ? formatDecimal(line.qty) : ""}
                          onChange={(e) => {
                            groupTyping(e.target, e.nativeEvent);
                            const raw = e.target.value;
                            updateLine(index, { qty: raw === "" ? "" : (parseIdrQty(raw) ?? raw) });
                          }}
                          onKeyDown={(e) => handleKeyDown(e, index, "qty")}
                          onPaste={(e) => handlePaste(e, index, "qty")}
                        />
                      )}
                    </td>
                    <td role="gridcell" className="col-unit">
                      {readOnly ? (
                        <span>{line.unit || "—"}</span>
                      ) : (
                        <input
                          className="grid-input"
                          list={unitOptions.length > 0 ? unitListId : undefined}
                          data-grid-row={index}
                          data-grid-field="unit"
                          aria-label={`Satuan baris ${index + 1}`}
                          aria-invalid={Boolean(line.fieldErrors?.unit)}
                          placeholder="pcs"
                          value={line.unit}
                          onChange={(e) => updateLine(index, { unit: e.target.value })}
                          onKeyDown={(e) => handleKeyDown(e, index, "unit")}
                          onPaste={(e) => handlePaste(e, index, "unit")}
                        />
                      )}
                    </td>
                    {!hideCost && (
                      <td role="gridcell" className="col-price">
                        {readOnly ? (
                          <span className="numeric">{line.price ? formatDecimal(line.price) : "—"}</span>
                        ) : (
                          <input
                            className="grid-input numeric"
                            inputMode="decimal"
                            data-grid-row={index}
                            data-grid-field="price"
                            aria-label={`Harga baris ${index + 1}`}
                            aria-invalid={Boolean(line.fieldErrors?.price)}
                            placeholder="0,00"
                            value={line.price ? formatDecimal(line.price) : ""}
                            onChange={(e) => {
                              groupTyping(e.target, e.nativeEvent);
                            const raw = e.target.value;
                              updateLine(index, { price: raw === "" ? "" : (parseIdrAmount(raw) ?? raw) });
                            }}
                            onKeyDown={(e) => handleKeyDown(e, index, "price")}
                            onPaste={(e) => handlePaste(e, index, "price")}
                          />
                        )}
                      </td>
                    )}
                    {!hideCost && (
                      <td role="gridcell" className="col-discount">
                        {readOnly ? (
                          <span className="numeric">{line.discountPercent ? `${formatDecimal(line.discountPercent)}%` : "0%"}</span>
                        ) : (
                        <input
                          className="grid-input numeric"
                          inputMode="decimal"
                          data-grid-row={index}
                          data-grid-field="discountPercent"
                          aria-label={`Diskon persen baris ${index + 1}`}
                          aria-invalid={Boolean(line.fieldErrors?.discountPercent || validateDiscountPercent(line.discountPercent || ""))}
                          placeholder="0"
                          value={line.discountPercent ? formatDecimal(line.discountPercent) : ""}
                          onChange={(e) => {
                            groupTyping(e.target, e.nativeEvent);
                            const raw = e.target.value;
                            const nextVal = raw === "" ? "0" : (parseIdrQty(raw, 2) ?? raw);
                            const discErr = raw === "" ? undefined : (validateDiscountPercent(nextVal) ?? undefined);
                            updateLine(index, {
                              discountPercent: nextVal,
                              fieldErrors: { ...line.fieldErrors, discountPercent: discErr },
                            });
                          }}
                          onKeyDown={(e) => handleKeyDown(e, index, "discountPercent")}
                          onPaste={(e) => handlePaste(e, index, "discountPercent")}
                        />
                        )}
                      </td>
                    )}
                    <td role="gridcell" className="col-tax">
                      {readOnly ? (
                        <span>{taxOptions.find((opt) => opt.value === line.taxCode)?.label ?? (line.taxCode || "—")}</span>
                      ) : (
                        <Select
                          className="grid-input"
                          data-grid-row={index}
                          data-grid-field="taxCode"
                          aria-label={`Pajak baris ${index + 1}`}
                          aria-invalid={Boolean(line.fieldErrors?.taxCode)}
                          value={line.taxCode}
                          onChange={(e) => {
                            const selected = taxOptions.find((opt) => opt.value === e.target.value);
                            updateLine(index, {
                              taxCode: e.target.value,
                              taxRate: selected?.rate,
                              taxInclusive: selected?.inclusive,
                            });
                          }}
                          onKeyDown={(e) => handleKeyDown(e, index, "taxCode")}
                        >
                          <option value="">Tanpa pajak</option>
                          {taxOptions.map((opt) => (
                            <option key={opt.value} value={opt.value}>{opt.label}</option>
                          ))}
                        </Select>
                      )}
                    </td>
                    {!hideCost && (
                      <td role="gridcell" className="col-subtotal numeric">
                        {blank ? "" : formatDecimal(amounts.net)}
                      </td>
                    )}
                    {!readOnly && (
                      <td role="gridcell" className="col-remove">
                        {!blank && (
                          <button
                            type="button"
                            className="remove-btn"
                            aria-label={`Hapus baris ${index + 1}`}
                            title="Hapus baris (Ctrl+Delete)"
                            onClick={() => removeLine(index)}
                          >
                            <Trash2 />
                          </button>
                        )}
                      </td>
                    )}
                  </tr>
                  {hasAllocations && (
                    <tr className="row-tracking">
                      <td />
                      <td colSpan={colSpan - 1}>
                        <div className="tracking-bar">
                          <span className="tracking-summary">↳ {allocationSummary}</span>
                          {!readOnly && onEditTracking && (
                            <button
                              type="button"
                              className="tracking-action"
                              onClick={() => onEditTracking(line, index)}
                            >
                              Ubah batch/seri
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  )}
                  {line.error && (
                    <tr className="grid-error-row" role="alert">
                      <td colSpan={colSpan}>{line.error}</td>
                    </tr>
                  )}
                </FragmentRow>
              );
            })}
          </tbody>
        </table>
      </div>
      {!readOnly && (
        <div className="line-grid-footer">
          <button type="button" className="button outline" onClick={addRowAndFocus}>
            <Plus /> Tambah baris
          </button>
          <span className="line-grid-hint">
            Enter: pindah kolom · ↑↓: baris · Alt+↓: salin atas · Ctrl+Delete: hapus · Tempel langsung dari Excel
          </span>
        </div>
      )}
    </div>
  );
}

function FragmentRow({ children }: { children: React.ReactNode }) {
  return <>{children}</>;
}

export function DocumentTotals({
  subtotal,
  discount,
  dpp,
  tax,
  total,
  currency = "Rp",
  taxLabel = "PPN",
}: {
  subtotal: string;
  discount: string;
  dpp: string;
  tax: string;
  total: string;
  currency?: string;
  taxLabel?: string;
}) {
  return (
    <dl className="document-totals" aria-label="Ringkasan total dokumen">
      <div className="document-totals-row">
        <dt>Subtotal</dt>
        <dd>{currency} {formatDecimal(subtotal)}</dd>
      </div>
      {!isZeroDecimal(discount) && (
        <div className="document-totals-row">
          <dt>Diskon</dt>
          <dd>-{currency} {formatDecimal(discount)}</dd>
        </div>
      )}
      <div className="document-totals-row">
        <dt>DPP</dt>
        <dd>{currency} {formatDecimal(dpp)}</dd>
      </div>
      <div className="document-totals-row">
        <dt>{taxLabel}</dt>
        <dd>{currency} {formatDecimal(tax)}</dd>
      </div>
      <div className="document-totals-row grand">
        <dt>Total</dt>
        <dd>{currency} {formatDecimal(total)}</dd>
      </div>
    </dl>
  );
}
