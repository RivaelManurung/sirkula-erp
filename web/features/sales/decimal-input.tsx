"use client";

import { useEffect, useState } from "react";
import { compareDecimal, formatDecimal, formatQty, groupTyping, parseIdrAmount, parseIdrQty } from "@/lib/decimal";

export function DecimalInput({
  value,
  onChange,
  qty = false,
  trim = false,
  label,
  max,
  maxMessage,
  error,
}: {
  value: string;
  onChange: (v: string) => void;
  qty?: boolean;
  /** Jumlah dan persen: tampil tanpa desimal nol. */
  trim?: boolean;
  label?: string;
  max?: string;
  maxMessage?: string;
  error?: string | null;
}) {
  const show = trim ? formatQty : formatDecimal;
  const parse = (t: string) => (qty ? parseIdrQty(t, 6) : parseIdrAmount(t));
  const [text, setText] = useState(() => (value ? show(value) : ""));
  const [bad, setBad] = useState(false);
  const [rangeError, setRangeError] = useState("");

  useEffect(() => {
    setText((t) => {
      if (t === "") return value ? show(value) : "";
      const parsed = parse(t);
      if (parsed !== null && parsed === value) return t;
      if (parsed === null && t === value) return t;
      return value ? show(value) : "";
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value]);

  function checkRange(parsed: string | null, raw: string) {
    if (raw.trim() === "") { setRangeError(""); return; }
    if (raw.trim().startsWith("-")) { setRangeError("Nilai tidak boleh negatif."); return; }
    if (parsed !== null && max !== undefined && compareDecimal(parsed, max) > 0) {
      setRangeError(maxMessage ?? `Maksimal ${formatDecimal(max)}.`);
      return;
    }
    setRangeError("");
  }

  const message = error || rangeError || (bad ? (text.trim().startsWith("-") ? "Nilai tidak boleh negatif." : "Format angka tidak valid.") : "");

  return (
    <div className="decimal-input-wrap">
      <input
        aria-label={label}
        inputMode="decimal"
        aria-invalid={Boolean(message || bad) || undefined}
        value={text}
        onChange={(e) => {
          groupTyping(e.target, e.nativeEvent);
          const t = e.target.value;
          setText(t);
          if (t.trim() === "") {
            setBad(false);
            setRangeError("");
            onChange("");
            return;
          }
          const parsed = parse(t);
          if (parsed === null) {
            setBad(true);
            checkRange(null, t);
            onChange(t);
          } else {
            setBad(false);
            checkRange(parsed, t);
            onChange(parsed);
          }
        }}
        onBlur={() => {
          const parsed = parse(text);
          if (parsed !== null) {
            checkRange(parsed, text);
            onChange(parsed);
            setText(show(parsed));
          } else if (text.trim() !== "") {
            setBad(true);
            checkRange(null, text);
          }
        }}
      />
      {message && <span className="field-error" role="alert">{message}</span>}
    </div>
  );
}
