const paths: Record<string, string> = {
  item: "/inventory/items", branch: "/settings/branches", doc_record: "/documents",
  party: "/contacts/list", account: "/finance/accounts", warehouse: "/inventory/warehouses",
  fixed_asset: "/accounting/fixed-assets", employee: "/hr/employees", hr_employee: "/hr/employees",
  sales_order: "/sales/orders", quotation: "/sales/quotations", delivery_note: "/sales/deliveries",
  sales_invoice: "/sales/invoices", sales_return: "/sales/returns", customer_receipt: "/sales/receipts",
  credit_note: "/sales/credit-notes", purchase_request: "/purchasing/requests", purchase_order: "/purchasing/orders",
  goods_receipt: "/purchasing/receipts", vendor_bill: "/purchasing/bills", payment: "/purchasing/payments",
  purchase_return: "/purchasing/returns", debit_note: "/purchasing/debit-notes",
  expense_claim: "/finance/expense-claims",
  stock_disposal: "/sales/disposals", transfer_request: "/purchasing/transfer-requests",
  cash_transfer: "/finance/cash-transfers", cash_transaction: "/finance/cash-transactions",
  stock_transfer: "/inventory/transfers", journal_entry: "/finance/journals",
  stock_adjustment: "/inventory/adjustments", stock_count: "/inventory/stock-counts", stock_opening: "/inventory/opening-stock",
};

const linkedLists = new Set(["expense_claim", "party", "account", "warehouse", "fixed_asset", "employee", "hr_employee", "stock_transfer", "journal_entry", "stock_adjustment", "stock_count", "stock_opening"]);

export function documentHref(entity: string, id: string) {
  if (entity === "journal_entry" && id) return `/finance/journals?entry=${encodeURIComponent(id)}`;
  if (entity === "approval_request" && id) return "/purchasing/approvals";
  if (entity === "job_record" && id) return "/settings/system";
  const path = paths[entity];
  if (!path || !id) return undefined;
  return linkedLists.has(entity) ? `${path}?document=${encodeURIComponent(id)}` : `${path}/${encodeURIComponent(id)}`;
}

const entities: Record<string, string> = {
  items: "item", journals: "journal_entry", parties: "party", accounts: "account", warehouses: "warehouse", "hr/employees": "hr_employee",
  "fixed-assets": "fixed_asset", "sales-orders": "sales_order", quotations: "quotation", "delivery-notes": "delivery_note",
  "sales-invoices": "sales_invoice", "sales-returns": "sales_return", "customer-receipts": "customer_receipt",
  "credit-notes": "credit_note", "purchase-requests": "purchase_request", "purchase-orders": "purchase_order",
  "transfer-requests": "transfer_request", "goods-receipts": "goods_receipt", "vendor-bills": "vendor_bill", payments: "payment",
  "purchase-returns": "purchase_return", "debit-notes": "debit_note", "stock-transfers": "stock_transfer",
  "stock-adjustments": "stock_adjustment", "stock-counts": "stock_count", "stock-openings": "stock_opening",
  "stock-value-adjustments": "stock_value_adjustment", "stock-disposals": "stock_disposal",
  "fiscal-years": "fiscal_year", dimensions: "dimension", "tax-codes": "tax_code", uoms: "uom",
  "item-categories": "item_category", "party-groups": "party_group", territories: "territory",
  "payment-terms": "payment_term", "price-lists": "price_list", branches: "branch",
  "work-orders": "work_order", "job-cards": "job_card", boms: "bom", routings: "routing",
  "work-centers": "work_center", "quality-inspections": "quality_inspection",
  "subcontract-orders": "subcontract_order", "mrp-proposals": "mrp_proposal", documents: "doc_record",
};

export function entityForEndpoint(endpoint: string) {
  const key = endpoint.split("?")[0].replace(/^\//, "");
  return entities[key] ?? entities[key.replace(/^manufacturing\//, "")];
}

const writeResources: Record<string, string[]> = {
  item: ["items"], uom: ["items"], item_category: ["items"], warehouse: ["inventory"], branch: ["branches"],
  party: ["contacts"], party_group: ["contacts"], territory: ["contacts"], payment_term: ["contacts"],
  account: ["accounting"], journal_entry: ["accounting"], journal_draft: ["accounting"], fixed_asset: ["accounting"],
  dimension: ["accounting"], fiscal_year: ["accounting"], stock_transfer: ["inventory"], stock_adjustment: ["inventory"],
  stock_count: ["inventory"], stock_opening: ["inventory"], stock_value_adjustment: ["inventory"], stock_disposal: ["inventory"],
  purchase_order: ["purchase_orders"], purchase_request: ["purchase_orders"], goods_receipt: ["goods_receipts"],
  purchase_return: ["goods_receipts"], quotation: ["sales_orders"], sales_order: ["sales_orders"],
  delivery_note: ["deliveries"], sales_return: ["deliveries"], vendor_bill: ["invoices_payments"], payment: ["invoices_payments"],
  customer_receipt: ["invoices_payments"], sales_invoice: ["invoices_payments"], credit_note: ["invoices_payments"],
  debit_note: ["invoices_payments"], price_list: ["pricing"], tax_code: ["tax"], doc_record: ["documents"], hr_employee: ["hr_payroll"],
  work_order: ["production"], job_card: ["production"], bom: ["production"], routing: ["production"], work_center: ["production"],
  quality_inspection: ["production"], subcontract_order: ["production"], mrp_proposal: ["production"],
};
export function documentWritePermissions(entity: string) {
  return (writeResources[entity] ?? []).flatMap((resource) => ["create", "post", "cancel"].map((action) => `${resource}:${action}`));
}
