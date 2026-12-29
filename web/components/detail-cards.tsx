import { DetailSection } from "./detail-layout";
import { display, type Pair, type Row } from "./resource-list";

/** Daftar nama (peran, cabang) ditampilkan sebagai label, bukan kalimat berkoma. */
function names(value: unknown) {
  if (!Array.isArray(value) || !value.length) return null;
  return value.every((item) => item && typeof item === "object" && typeof item.name === "string"
    && Object.keys(item).every((key) => ["id", "code", "name"].includes(key))) ? value as { name: string }[] : null;
}

const empty = (value: unknown) => value === null || value === "" || (Array.isArray(value) && !value.length);

/** Rincian satu baris: kotak per kelompok, label di kiri, isian kosong disembunyikan. */
export function DetailCards({ row, columns }: { row: Row; columns: Pair[] }) {
  // Status sudah tampil di judul; jangan diulang.
  const shown = columns.filter((column) => column.key !== "status" && !(column.key in row && empty(row[column.key])));
  const groups = Array.from(new Set(shown.map((column) => column.group ?? "Informasi utama")));
  return <div className="detail-cards">{groups.map((group) => <DetailSection key={group} title={group}>
    <dl className="detail-rows">
      {shown.filter((column) => (column.group ?? "Informasi utama") === group).map((column) => {
        const render = column.render;
        const value = row[column.key];
        const list = names(value);
        return <div key={column.key} className={!list && typeof value === "object" && value !== null ? "wide" : undefined}>
          <dt>{column.label}</dt>
          <dd>{list ? <span className="chip-list">{list.map((item) => <span className="chip" key={item.name}>{item.name}</span>)}</span>
            : render ? render(row) : /(^id$|Id$)/.test(column.key) ? "—" : display(value)}</dd>
        </div>;
      })}
    </dl>
  </DetailSection>)}</div>;
}
