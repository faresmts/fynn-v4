export type User = {
  id: number;
  household_id: number;
  name: string;
  email: string;
  csrf: string;
};
export type Account = {
  id: number;
  name: string;
  kind: string;
  opening_cents: number;
  opening_date: string;
  balance_cents: number;
};
export type Category = { id: number; name: string; type: string };
export type Transaction = {
  personal_share_cents?: number;
  invoice_payment: boolean;
  settlement_receipt: boolean;
  id: number;
  type: string;
  description: string;
  amount_cents: number;
  expected_cents: number;
  account_id: number;
  destination_id: number | null;
  category_id: number | null;
  date: string;
  competence: string;
  due_date: string;
  status: string;
  paid_date: string | null;
  visibility: string;
  recurring_rule_id: number | null;
  version: number;
  category: string;
  account: string;
  owner_id: number;
};
export type Totals = {
  income_cents: number;
  expense_cents: number;
  pending_cents: number;
  result_cents: number;
  cash_cents: number;
};
export type Dashboard = {
  card_totals: { card_id: number; purchase_cents: number; shared_cents: number; due_cents: number }[];
  month: string;
  context: string;
  totals: Totals;
  previous: Totals;
  balance_cents: number | null;
  available_cents: number | null;
  accounts: Account[];
  history: ({ month: string; count: number } & Totals)[];
  categories: { name: string; amount_cents: number }[];
  contributors: {
    user_id: number;
    name: string;
    paid_cents: number;
    responsibility_cents: number;
    repassed_cents: number;
    received_cents: number;
    balance_cents: number;
  }[];
  household_expenses: {
    source: 'transaction' | 'invoice';
    shared_by: string;
    mode: 'monthly_income_ratio' | 'equal' | 'custom' | 'needs_income';
    version: number;
    shares: Record<string,number>;
    id: number;
    description: string;
    category: string;
    amount_cents: number;
    status: string;
    due_date: string;
  }[];
  recent: Transaction[];
  upcoming: Transaction[];
  today: string;
};
export type Rule = {
  id: number;
  description: string;
  amount_cents: number;
  day: number;
  account_id: number;
  category_id: number;
  starts_on: string;
  type: 'expense' | 'income';
  frequency: 'monthly' | 'annual';
  ends_on: string;
  adjusted_cents: number;
  adjusted_from: string;
  shared: boolean;
};
export type Settlement = {
  receipt_linked: boolean;
  existing_receipt: boolean;
  id: number;
  sender_id: number;
  sender: string;
  receiver_id: number;
  receiver: string;
  amount_cents: number;
  month: string;
  settled_on: string;
  note: string;
};
export type Goal = {
  id: number;
  owner_id: number;
  owner: string;
  name: string;
  target_cents: number;
  saved_cents: number;
  deadline: string | null;
  visibility: string;
  progress_bps: number;
  priority: number;
};
export type IncomeSnapshot = {
  id: number;
  user_id: number;
  user_name: string;
  month: string;
  income_cents: number;
  rule_mode: 'monthly_income_ratio' | 'equal' | 'custom';
  confirmed: boolean;
  version: number;
};
export type SharingSummary = {
  month: string;
  status: 'ready' | 'needs_rule';
  total_income_cents: number;
  people: {
    id: number;
    name: string;
    income_cents: number;
    confirmed: boolean;
    ratio_bps: number;
  }[];
  message?: string;
};

export type ProjectedPeriod = {
  expected_settlement_cents?: number;
  date: string;
  income_cents: number;
  expense_cents: number;
  balance_cents: number;
};

export type CashForecast = {
  as_of: string;
  opening_cents: number;
  received_settlements_cents: number;
  minimum_cents: number;
  first_negative_date?: string;
  next_income_date?: string;
  budget_through: string;
  committed_cents: number;
  reserved_cents: number;
  available_cents: number;
  daily_limit_cents: number | null;
  month_to_date: ProjectedPeriod;
  days: ProjectedPeriod[];
  months: ProjectedPeriod[];
  events: {
    source: 'transaction' | 'recurring' | 'invoice' | 'financing' | 'provision' | 'estimate' | 'invoice_estimate' | 'card_installment' | 'card_subscription' | 'expected_settlement';
    source_id: number;
    kind: 'income' | 'expense';
    description: string;
    due_date: string;
    cash_date?: string;
    amount_cents: number;
    full_amount_cents?: number;
    personal_share_cents?: number;
  }[];
  shared_income_missing: boolean;
  card_averages: { card_id: number; name: string; monthly_cents: number; sample_months: number }[];
  provision_expenses: { source_id: number; description: string; due_date: string }[];
  provisions: Provision[];
  goal_plans: PlannedGoal[];
  health: {
    ninety_day_balance_cents: number | null;
    next_month_income_cents: number;
    next_month_cost_cents: number;
    commitment_bps: number | null;
    savings_bps: number | null;
    runway_tenths: number | null;
    next_month_known_commitments_cents: number;
  };
  unscheduled_financings: string[];
};

export type PlannedGoal = {
  id: number;
  name: string;
  deadline: string;
  remaining_cents: number;
  monthly_cents: number;
  expected_month?: string;
};

export type Provision = {
  id: number;
  name: string;
  target_cents: number;
  reserved_cents: number;
  due_date: string;
  transaction_id?: number;
  monthly_cents: number;
};
