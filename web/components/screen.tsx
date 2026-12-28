"use client";

import Link from "next/link";
import { ShieldAlert } from "lucide-react";
import { canAccessScreen, screens } from "@/lib/navigation";
import { AuditScreen, BranchesScreen, CompanyScreen, NumberingScreen, UsersScreen } from "@/features/admin";
import { AppearanceScreen } from "@/features/admin/appearance";
import { AppSettingsScreen, ImportsScreen, UserDefaultsScreen } from "@/features/admin/access-import";
import { EffectiveAccessScreen, WhoCanScreen } from "@/features/admin/access-review";
import { DocumentsScreen } from "@/features/documents";
import { PeriodsScreen, SystemScreen } from "@/features/system";
import {
  AccountMappingsScreen,
  AccountsScreen,
  DimensionsScreen,
  FiscalYearsScreen,
  ItemCategoriesScreen,
  ItemsScreen,
  PartiesScreen,
  PartyGroupsScreen,
  PaymentTermsScreen,
  TaxCodesScreen,
  TerritoriesScreen,
  UomsScreen,
  WarehousesScreen,
} from "@/features/masters";
import {
  BatchSerialScreen,
  StockAdjustmentsScreen,
  StockBalancesScreen,
  StockCardScreen,
  StockCountsScreen,
  StockOpeningsScreen,
  StockTransfersScreen,
  StockValuationReportScreen,
} from "@/features/inventory";
import {
  FinanceOpeningsScreen,
  GeneralLedgerReportScreen,
  JournalsScreen,
  JournalTemplatesScreen,
  OpenItemsScreen,
  TrialBalanceReportScreen,
} from "@/features/accounting";
import {
  APAgingScreen,
  ApprovalRulesScreen,
  ApprovalsScreen,
  BankAccountsScreen,
  PurchaseListScreen,
  PurchasingReportScreen,
  WithholdingTypesScreen,
} from "@/features/purchasing";
import {
  ARAgingScreen,
  BatchTraceScreen,
  CustomerStatementScreen,
  DeliveredNotInvoicedScreen,
  PriceListsScreen,
  SalesListScreen,
  SalesReportScreen,
  SalesSettingsScreen,
  StockReservationsScreen,
  TaxWithholdingSlipsScreen,
} from "@/features/sales";
import {
  BalanceSheetScreen,
  BankReconciliationScreen,
  CashFlowScreen,
  ClosingScreen,
  ExpenseClaimsScreen,
  IncomeStatementScreen,
  PaymentBatchesScreen,
  PettyCashFundsScreen,
} from "@/features/cash-bank";
import {
  EFakturScreen,
  PPNSummaryScreen,
  StampDutyScreen,
  TaxCalendarScreen,
  UnificationTaxScreen,
} from "@/features/tax";
import {
  AssignmentsScreen,
  MinStockScreen,
  RelatedEntriesScreen,
  StagingStatusScreen,
} from "@/features/collaboration";
import {
  LandedCostsScreen,
  RestockSuggestionsScreen,
  RfqsScreen,
  VendorPriceListsScreen,
} from "@/features/procurement";
import {
  BundlesScreen,
  ItemSubstitutesScreen,
  ItemVariantsScreen,
  PartnerItemCodesScreen,
  PromosScreen,
  RepacksScreen,
} from "@/features/catalog";
import {
  AtpScreen,
  BarcodeLabelsScreen,
  MobileWarehouseScreen,
  PickListsScreen,
  ShipmentsScreen,
} from "@/features/fulfillment";
import { PosSessionsScreen, PosTerminalScreen } from "@/features/pos";
import { CollectionsScreen, EmailSettingsScreen } from "@/features/collections-email";
import { PageHeader } from "./page-header";
import { useSession } from "./session";
import { EmptyState } from "./table";
import { ExitsScreen, LoansScreen, PayrollRunsScreen, PayrollSetupScreen, PayslipsScreen } from "@/features/payroll";
import { AttendanceScreen, ContractsScreen, EmployeesScreen, HrSettingsScreen, LeaveScreen, OvertimeScreen } from "@/features/hr";
import { ActivitiesScreen, Customer360Screen, ForecastScreen, LeadsScreen, PipelineScreen, SalesTargetsScreen } from "@/features/crm";
import { ApiTokensScreen, CustomFieldsScreen, WebhooksScreen } from "@/features/integration";
import { AssetCategoriesScreen, FixedAssetsScreen } from "@/features/assets";
import { BadDebtWriteoffsScreen, BudgetsScreen, CashProjectionScreen, CurrenciesScreen, DeferredSchedulesScreen, PostDatedChequesScreen, RecurringJournalsScreen } from "@/features/treasury";
import { DropShipsScreen, MarketplaceSettlementsScreen, Pph22MarketplaceScreen, UmkmTaxScreen, WarehouseBinsScreen } from "@/features/logistics";
import { ApprovalDelegationsScreen, BulkApprovalsScreen, DocumentArchiveScreen, OverdueApprovalsScreen, PivotScreen, PrintTemplatesScreen } from "@/features/workflow";

import { BomsScreen, RoutingsScreen, WorkCentersScreen } from "@/features/production/masters";
import { JobCardsScreen, WorkOrdersScreen } from "@/features/production/orders";
import { ForecastsScreen, MrpScreen } from "@/features/production/planning";
import { QualityScreen } from "@/features/production/quality";
import { ProductionBatchTraceScreen, WipScreen } from "@/features/production/reports";
import { SubcontractScreen } from "@/features/production/subcontract";

const content = {
  "/production/work-centers": WorkCentersScreen,
  "/production/routings": RoutingsScreen,
  "/production/boms": BomsScreen,
  "/production/work-orders": WorkOrdersScreen,
  "/production/job-cards": JobCardsScreen,
  "/production/wip": WipScreen,
  "/production/batch-trace": ProductionBatchTraceScreen,
  "/production/quality-inspections": QualityScreen,
  "/production/subcontract-orders": SubcontractScreen,
  "/production/demand-forecasts": ForecastsScreen,
  "/production/mrp": MrpScreen,
  "/documents": DocumentsScreen,
  "/assignments": () => <AssignmentsScreen path="/assignments" />,
  "/related-entries": () => <RelatedEntriesScreen path="/related-entries" />,
  "/sales/quotations": () => <SalesListScreen path="/sales/quotations" />,
  "/sales/orders": () => <SalesListScreen path="/sales/orders" />,
  "/sales/deliveries": () => <SalesListScreen path="/sales/deliveries" />,
  "/sales/invoices": () => <SalesListScreen path="/sales/invoices" />,
  "/sales/receipts": () => <SalesListScreen path="/sales/receipts" />,
  "/sales/returns": () => <SalesListScreen path="/sales/returns" />,
  "/sales/credit-notes": () => <SalesListScreen path="/sales/credit-notes" />,
  "/sales/offsets": () => <SalesListScreen path="/sales/offsets" />,
  "/sales/price-lists": () => <PriceListsScreen path="/sales/price-lists" />,
  "/sales/withholding-slips": () => <TaxWithholdingSlipsScreen path="/sales/withholding-slips" />,
  "/sales/reservations": () => <StockReservationsScreen path="/sales/reservations" />,
  "/sales/batch-trace": () => <BatchTraceScreen path="/sales/batch-trace" />,
  "/sales/disposals": () => <SalesListScreen path="/sales/disposals" />,
  "/sales/ar-aging": () => <ARAgingScreen path="/sales/ar-aging" />,
  "/sales/customer-statement": () => <CustomerStatementScreen path="/sales/customer-statement" />,
  "/sales/reports": () => <SalesReportScreen path="/sales/reports" />,
  "/sales/delivered-not-invoiced": () => <DeliveredNotInvoicedScreen path="/sales/delivered-not-invoiced" />,
  "/sales/settings": () => <SalesSettingsScreen path="/sales/settings" />,
  "/sales/promos": () => <PromosScreen path="/sales/promos" />,
  "/sales/collections": () => <CollectionsScreen path="/sales/collections" />,
  "/pos/sessions": () => <PosSessionsScreen path="/pos/sessions" />,
  "/pos/terminal": () => <PosTerminalScreen path="/pos/terminal" />,
  "/inventory/items": ItemsScreen,
  "/inventory/stock": StockBalancesScreen,
  "/inventory/batches-serials": BatchSerialScreen,
  "/inventory/opening-stock": StockOpeningsScreen,
  "/inventory/adjustments": StockAdjustmentsScreen,
  "/inventory/transfers": StockTransfersScreen,
  "/inventory/stock-counts": StockCountsScreen,
  "/inventory/warehouses": WarehousesScreen,
  "/inventory/stock-card": StockCardScreen,
  "/inventory/stock-reports": StockValuationReportScreen,
  "/inventory/units": UomsScreen,
  "/inventory/categories": ItemCategoriesScreen,
  "/inventory/min-stock": () => <MinStockScreen path="/inventory/min-stock" />,
  "/inventory/restock": () => <RestockSuggestionsScreen path="/inventory/restock" />,
  "/inventory/variants": () => <ItemVariantsScreen path="/inventory/variants" />,
  "/inventory/bundles": () => <BundlesScreen path="/inventory/bundles" />,
  "/inventory/substitutes": () => <ItemSubstitutesScreen path="/inventory/substitutes" />,
  "/inventory/partner-codes": () => <PartnerItemCodesScreen path="/inventory/partner-codes" />,
  "/inventory/repacks": () => <RepacksScreen path="/inventory/repacks" />,
  "/inventory/atp": () => <AtpScreen path="/inventory/atp" />,
  "/inventory/pick-lists": () => <PickListsScreen path="/inventory/pick-lists" />,
  "/inventory/shipments": () => <ShipmentsScreen path="/inventory/shipments" />,
  "/inventory/mobile": () => <MobileWarehouseScreen path="/inventory/mobile" />,
  "/inventory/labels": () => <BarcodeLabelsScreen path="/inventory/labels" />,
  "/purchasing/requests": () => <PurchaseListScreen path="/purchasing/requests" />,
  "/purchasing/orders": () => <PurchaseListScreen path="/purchasing/orders" />,
  "/purchasing/receipts": () => <PurchaseListScreen path="/purchasing/receipts" />,
  "/purchasing/bills": () => <PurchaseListScreen path="/purchasing/bills" />,
  "/purchasing/payments": () => <PurchaseListScreen path="/purchasing/payments" />,
  "/purchasing/returns": () => <PurchaseListScreen path="/purchasing/returns" />,
  "/purchasing/debit-notes": () => <PurchaseListScreen path="/purchasing/debit-notes" />,
  "/purchasing/transfer-requests": () => <PurchaseListScreen path="/purchasing/transfer-requests" />,
  "/purchasing/terms-templates": () => <PurchaseListScreen path="/purchasing/terms-templates" />,
  "/purchasing/approvals": () => <ApprovalsScreen path="/purchasing/approvals" />,
  "/purchasing/approval-rules": () => <ApprovalRulesScreen path="/purchasing/approval-rules" />,
  "/purchasing/ap-aging": () => <APAgingScreen path="/purchasing/ap-aging" />,
  "/purchasing/reports": () => <PurchasingReportScreen path="/purchasing/reports" />,
  "/purchasing/rfqs": () => <RfqsScreen path="/purchasing/rfqs" />,
  "/purchasing/vendor-price-lists": () => <VendorPriceListsScreen path="/purchasing/vendor-price-lists" />,
  "/purchasing/landed-costs": () => <LandedCostsScreen path="/purchasing/landed-costs" />,
  "/finance/bank-accounts": () => <BankAccountsScreen path="/finance/bank-accounts" />,
  "/finance/cash-transfers": () => <PurchaseListScreen path="/finance/cash-transfers" />,
  "/finance/cash-transactions": () => <PurchaseListScreen path="/finance/cash-transactions" />,
  "/finance/withholding-types": () => <WithholdingTypesScreen path="/finance/withholding-types" />,
  "/finance/petty-cash": () => <PettyCashFundsScreen path="/finance/petty-cash" />,
  "/finance/expense-claims": () => <ExpenseClaimsScreen path="/finance/expense-claims" />,
  "/finance/bank-reconciliation": () => <BankReconciliationScreen path="/finance/bank-reconciliation" />,
  "/finance/payment-batches": () => <PaymentBatchesScreen path="/finance/payment-batches" />,
  "/finance/balance-sheet": () => <BalanceSheetScreen path="/finance/balance-sheet" />,
  "/finance/income-statement": () => <IncomeStatementScreen path="/finance/income-statement" />,
  "/finance/cash-flow": () => <CashFlowScreen path="/finance/cash-flow" />,
  "/finance/closing": () => <ClosingScreen path="/finance/closing" />,
  "/contacts/list": PartiesScreen,
  "/contacts/payment-terms": PaymentTermsScreen,
  "/contacts/groups": PartyGroupsScreen,
  "/contacts/territories": TerritoriesScreen,
  "/finance/journals": JournalsScreen,
  "/finance/journal-templates": JournalTemplatesScreen,
  "/finance/opening-balances": FinanceOpeningsScreen,
  "/finance/open-items": OpenItemsScreen,
  "/finance/accounts": AccountsScreen,
  "/finance/periods": PeriodsScreen,
  "/finance/fiscal-years": FiscalYearsScreen,
  "/finance/general-ledger": GeneralLedgerReportScreen,
  "/finance/trial-balance": TrialBalanceReportScreen,
  "/finance/dimensions": DimensionsScreen,
  "/finance/account-mappings": AccountMappingsScreen,
  "/tax/codes": TaxCodesScreen,
  "/tax/efaktur": () => <EFakturScreen path="/tax/efaktur" />,
  "/tax/ppn-summary": () => <PPNSummaryScreen path="/tax/ppn-summary" />,
  "/tax/unification": () => <UnificationTaxScreen path="/tax/unification" />,
  "/tax/calendar": () => <TaxCalendarScreen path="/tax/calendar" />,
  "/tax/stamp-duty": () => <StampDutyScreen path="/tax/stamp-duty" />,
  "/settings/company": CompanyScreen,
  "/settings/branches": BranchesScreen,
  "/settings/users": UsersScreen,
  "/settings/effective-permissions": EffectiveAccessScreen,
  "/settings/who-can": WhoCanScreen,
  "/settings/my-defaults": UserDefaultsScreen,
  "/settings/numbering": NumberingScreen,
  "/settings/import": ImportsScreen,
  "/settings/application": AppSettingsScreen,
  "/settings/appearance": AppearanceScreen,
  "/settings/audit": AuditScreen,
  "/settings/system": SystemScreen,
  "/accounting/fixed-assets": () => <FixedAssetsScreen path="/accounting/fixed-assets" />,
  "/accounting/asset-categories": () => <AssetCategoriesScreen path="/accounting/asset-categories" />,
  "/sales/drop-ships": () => <DropShipsScreen path="/sales/drop-ships" />,
  "/sales/marketplace-settlements": () => <MarketplaceSettlementsScreen path="/sales/marketplace-settlements" />,
  "/tax/umkm": () => <UmkmTaxScreen path="/tax/umkm" />,
  "/tax/pph22-marketplace": () => <Pph22MarketplaceScreen path="/tax/pph22-marketplace" />,
  "/inventory/bins": () => <WarehouseBinsScreen path="/inventory/bins" />,
  "/purchasing/approval-delegations": () => <ApprovalDelegationsScreen path="/purchasing/approval-delegations" />,
  "/purchasing/bulk-approvals": () => <BulkApprovalsScreen path="/purchasing/bulk-approvals" />,
  "/purchasing/overdue-approvals": () => <OverdueApprovalsScreen path="/purchasing/overdue-approvals" />,
  "/settings/print-templates": () => <PrintTemplatesScreen path="/settings/print-templates" />,
  "/settings/document-archive": () => <DocumentArchiveScreen path="/settings/document-archive" />,
  "/finance/pivot": () => <PivotScreen path="/finance/pivot" />,
  "/finance/recurring-journals": () => <RecurringJournalsScreen path="/finance/recurring-journals" />,
  "/finance/deferred-schedules": () => <DeferredSchedulesScreen path="/finance/deferred-schedules" />,
  "/finance/budgets": () => <BudgetsScreen path="/finance/budgets" />,
  "/finance/bad-debt-writeoffs": () => <BadDebtWriteoffsScreen path="/finance/bad-debt-writeoffs" />,
  "/finance/post-dated-cheques": () => <PostDatedChequesScreen path="/finance/post-dated-cheques" />,
  "/finance/cash-projection": () => <CashProjectionScreen path="/finance/cash-projection" />,
  "/finance/currencies": () => <CurrenciesScreen path="/finance/currencies" />,
  "/settings/custom-fields": () => <CustomFieldsScreen path="/settings/custom-fields" />,
  "/settings/api-tokens": () => <ApiTokensScreen path="/settings/api-tokens" />,
  "/settings/webhooks": () => <WebhooksScreen path="/settings/webhooks" />,
  "/crm/pipeline": () => <PipelineScreen path="/crm/pipeline" />,
  "/crm/leads": () => <LeadsScreen path="/crm/leads" />,
  "/crm/activities": () => <ActivitiesScreen path="/crm/activities" />,
  "/crm/customers": () => <Customer360Screen path="/crm/customers" />,
  "/crm/targets": () => <SalesTargetsScreen path="/crm/targets" />,
  "/crm/forecast": () => <ForecastScreen path="/crm/forecast" />,
  "/hr/employees": () => <EmployeesScreen path="/hr/employees" />,
  "/hr/contracts": () => <ContractsScreen path="/hr/contracts" />,
  "/hr/attendance": () => <AttendanceScreen path="/hr/attendance" />,
  "/hr/leave": () => <LeaveScreen path="/hr/leave" />,
  "/hr/overtime": () => <OvertimeScreen path="/hr/overtime" />,
  "/hr/settings": () => <HrSettingsScreen path="/hr/settings" />,
  "/hr/payroll": () => <PayrollRunsScreen path="/hr/payroll" />,
  "/hr/payroll-setup": () => <PayrollSetupScreen path="/hr/payroll-setup" />,
  "/hr/loans": () => <LoansScreen path="/hr/loans" />,
  "/hr/exits": () => <ExitsScreen path="/hr/exits" />,
  "/hr/payslips": () => <PayslipsScreen />,
  "/settings/staging": () => <StagingStatusScreen path="/settings/staging" />,
  "/settings/email": () => <EmailSettingsScreen path="/settings/email" />,
};

export function WorkScreen({ path }: { path: keyof typeof content }) {
  const user = useSession();
  const screen = screens.find((item) => item.path === path);
  const Content = content[path];
  if (!screen || !Content) return null;
  if (!canAccessScreen(user, screen)) return <>
    <PageHeader title={screen.title} />
    <EmptyState icon={ShieldAlert} title="Akses ditolak" description="Akun Anda tidak memiliki hak untuk membuka halaman ini."
      action={<Link href="/" className="button">Kembali ke beranda</Link>} />
  </>;
  return <Content />;
}
