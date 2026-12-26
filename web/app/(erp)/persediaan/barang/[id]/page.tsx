"use client";

import { useParams } from "next/navigation";
import { ItemPage } from "@/features/masters/item-page";

export default function Route() {
  const { id } = useParams<{ id: string }>();
  return <ItemPage key={id} id={id} />;
}
