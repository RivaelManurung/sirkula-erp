import { addDecimal, formatDecimal } from "@/lib/decimal";

/** Uang di layar kasir selalu dua desimal, apa pun presisi kolom asalnya. */
export const money = (value: string) => formatDecimal(addDecimal(value, "0", 2));
