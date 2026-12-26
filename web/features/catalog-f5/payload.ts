// Bentuk body API katalog F5. Tanpa impor agar dapat diuji langsung oleh node --test.

type Values = Record<string, unknown>;
type Item = { id: string; baseUomId: string };

const text = (value: unknown) => String(value ?? "").trim();
const uomOf = (items: Item[], itemId: string) => items.find((item) => item.id === itemId)?.baseUomId ?? "";

export function bundleBody(v: Values, items: Item[]) {
  const componentItemId = text(v.componentItemId);
  return {
    itemId: text(v.itemId),
    name: text(v.name),
    components: [{ componentItemId, uomId: uomOf(items, componentItemId), qty: text(v.componentQty) }],
  };
}

/** Cabang mengikuti gudang; arah "in" adalah bahan yang dipakai, "out" hasil jadinya. */
export function repackBody(v: Values, items: Item[], warehouses: { id: string; branchId: string }[]) {
  const warehouseId = text(v.warehouseId);
  const line = (direction: "in" | "out", itemId: string, qty: string) =>
    ({ direction, itemId, warehouseId, uomId: uomOf(items, itemId), qty });
  return {
    branchId: warehouses.find((warehouse) => warehouse.id === warehouseId)?.branchId ?? "",
    docDate: text(v.postingDate),
    postingDate: text(v.postingDate),
    notes: text(v.notes),
    lines: [line("in", text(v.inItemId), text(v.inQty)), line("out", text(v.outItemId), text(v.outQty))],
  };
}
