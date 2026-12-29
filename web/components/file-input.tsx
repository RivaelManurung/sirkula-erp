"use client";

import { useRef, type ComponentPropsWithRef } from "react";
import { Upload } from "lucide-react";

export function FileInput({ inputRef, fileName, ...props }: Omit<ComponentPropsWithRef<"input">, "type" | "ref"> & {
  inputRef?: React.RefObject<HTMLInputElement | null>;
  fileName?: string;
}) {
  const local = useRef<HTMLInputElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const ref = inputRef ?? local;
  return <div className="upload-input">
    <input {...props} ref={ref} type="file" className="control-native" tabIndex={-1} onInvalid={() => button.current?.focus()} />
    <button ref={button} type="button" className="button" disabled={props.disabled} onClick={() => ref.current?.click()}>
      <Upload /> Pilih berkas
    </button>
    <span>{fileName || "Belum ada berkas"}</span>
  </div>;
}
