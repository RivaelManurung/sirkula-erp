// Pure helpers for F2 purchasing/payment payloads (no React, no floats).

export const BANK_FEE_ACCOUNT_ID = "acc-5-9000";

export function isZeroDecimalString(value?: string | null): boolean {
  if (value === undefined || value === null) return true;
  const trimmed = value.trim();
  if (trimmed === "") return true;
  return /^-?0(?:\.0+)?$/.test(trimmed);
}

export type PaymentDeductionBody = { type: "pph" | "bank_fee"; amount: string; withholdingTypeId?: string; accountId?: string };
export type PaymentAllocationBody = { billId: string; amount: string };

export function buildPaymentDeductions(input: { pphAmount?: string; withholdingTypeId?: string; bankFeeAmount?: string }): PaymentDeductionBody[] {
  const out: PaymentDeductionBody[] = [];
  if (!isZeroDecimalString(input.pphAmount)) {
    out.push({ type: "pph", amount: String(input.pphAmount).trim(), withholdingTypeId: input.withholdingTypeId || "" });
  }
  if (!isZeroDecimalString(input.bankFeeAmount)) {
    out.push({ type: "bank_fee", amount: String(input.bankFeeAmount).trim(), accountId: BANK_FEE_ACCOUNT_ID });
  }
  return out;
}

export function buildPaymentAllocations(kind: string | undefined, billId: string | undefined, amount: string | undefined): PaymentAllocationBody[] {
  if (kind === "advance" || !billId || !amount) return [];
  return [{ billId, amount }];
}
