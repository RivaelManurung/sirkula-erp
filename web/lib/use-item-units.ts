"use client";

import { useEffect, useRef, useState } from "react";
import { api } from "./api";

type ItemUnits = { baseUomId?: string; uoms?: { uomId: string }[] };

export function useItemUnits(itemIds: string[]) {
  const requested = useRef(new Set<string>());
  const [byItem, setByItem] = useState<Record<string, string[]>>({});
  const key = [...new Set(itemIds.filter(Boolean))].sort().join(",");

  useEffect(() => {
    for (const id of key.split(",").filter(Boolean)) {
      if (requested.current.has(id)) continue;
      requested.current.add(id);
      api<{ data: ItemUnits }>(`/items/${encodeURIComponent(id)}`).then(({ data }) => {
        const units = [data.baseUomId ?? "", ...(data.uoms ?? []).map((unit) => unit.uomId)];
        setByItem((current) => ({ ...current, [id]: units.filter(Boolean) }));
      }).catch(() => { requested.current.delete(id); });
    }
  }, [key]);

  return byItem;
}
