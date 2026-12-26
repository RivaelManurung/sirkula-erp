"use client";

import { useEffect, useState } from "react";
import { formatDecimal, groupTyping, parseIdrAmount, parseIdrQty } from "@/lib/decimal";

export function DecimalInput({
  value,
  onChange,
  qty = false,
  label,
}: {
  value: string;
  onChange: (v: string) => void;
  qty?: boolean;
  label?: string;
}) {
  const parse = (t: string) => (qty ? parseIdrQty(t, 6) : parseIdrAmount(t));
  const [text, setText] = useState(() => (value ? formatDecimal(value) : ""));
  const [bad, setBad] = useState(false);

  useEffect(() => {
    setText((t) => {
      if (t === "") return value ? formatDecimal(value) : "";
      const parsed = parse(t);
      if (parsed !== null && parsed === value) return t;
      if (parsed === null && t === value) return t;
      return value ? formatDecimal(value) : "";
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value]);

  return (
    <input
      aria-label={label}
      inputMode="decimal"
      aria-invalid={bad || undefined}
      value={text}
      onChange={(e) => {
        groupTyping(e.target, e.nativeEvent);
        const t = e.target.value;
        setText(t);
        if (t.trim() === "") {
          setBad(false);
          onChange("");
          return;
        }
        const parsed = parse(t);
        if (parsed === null) {
          setBad(true);
          onChange(t);
        } else {
          setBad(false);
          onChange(parsed);
        }
      }}
      onBlur={() => {
        const parsed = parse(text);
        if (parsed !== null) {
          onChange(parsed);
          setText(formatDecimal(parsed));
        } else if (text.trim() !== "") {
          setBad(true);
        }
      }}
    />
  );
}
