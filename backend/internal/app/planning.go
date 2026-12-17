package app

import (
	"database/sql"
	"net/http"
	"slices"
	"strings"
	"time"
)

const planningDate = "2006-01-02"

type plannedEvent struct {
	Source        string        `json:"source"`
	ID            int64         `json:"source_id"`
	Kind          string        `json:"kind"`
	Description   string        `json:"description"`
	Due           string        `json:"due_date"`
	CashDate      string        `json:"cash_date,omitempty"`
	Amount        int64         `json:"amount_cents"`
	CategoryID    int64         `json:"category_id,omitempty"`
	Competence    string        `json:"-"`
	OwnerID       int64         `json:"-"`
	Shared        bool          `json:"-"`
	ManualShare   sql.NullInt64 `json:"-"`
	FullAmount    int64         `json:"full_amount_cents,omitempty"`
	PersonalShare *int64        `json:"personal_share_cents,omitempty"`
}

type projectedPeriod struct {
	Date               string `json:"date"`
	Income             int64  `json:"income_cents"`
	Expense            int64  `json:"expense_cents"`
	ExpectedSettlement int64  `json:"expected_settlement_cents,omitempty"`
	Balance            int64  `json:"balance_cents"`
}

type cashForecast struct {
	AsOf                string                `json:"as_of"`
	ReceivedSettlements int64                 `json:"received_settlements_cents"`
	Opening             int64                 `json:"opening_cents"`
	Minimum             int64                 `json:"minimum_cents"`
	FirstNegative       string                `json:"first_negative_date,omitempty"`
	NextIncome          string                `json:"next_income_date,omitempty"`
	BudgetThrough       string                `json:"budget_through"`
	Committed           int64                 `json:"committed_cents"`
	Reserved            int64                 `json:"reserved_cents"`
	Available           int64                 `json:"available_cents"`
	DailyLimit          *int64                `json:"daily_limit_cents"`
	MonthToDate         projectedPeriod       `json:"month_to_date"`
	Days                []projectedPeriod     `json:"days"`
	Months              []projectedPeriod     `json:"months"`
	Events              []plannedEvent        `json:"events"`
	ProvisionExpenses   []plannedEvent        `json:"provision_expenses"`
	SharedIncomeMissing bool                  `json:"shared_income_missing"`
	Provisions          []provision           `json:"provisions"`
	GoalPlans           []plannedGoal         `json:"goal_plans"`
	CardAverages        []cardSpendingAverage `json:"card_averages"`
	Health              forecastHealth        `json:"health"`
	Unscheduled         []string              `json:"unscheduled_financings"`
}

func (a *App) planningForecast(w http.ResponseWriter, r *http.Request, u User) {
	months := 12
	switch r.URL.Query().Get("months") {
	case "", "12":
	case "3":
		months = 3
	case "6":
		months = 6
	default:
		fail(w, 400, "Escolha um horizonte de 3, 6 ou 12 meses.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		fail(w, 500, "Não foi possível abrir a projeção.")
		return
	}
	defer tx.Rollback()
	asOf, _ := time.Parse(planningDate, today())
	forecast, err := projectCashWithEstimates(tx, u, asOf, months, r.URL.Query().Get("estimates") == "1", false)
	if err != nil {
		fail(w, 500, "Não foi possível calcular a projeção.")
		return
	}
	reply(w, 200, forecast)
}

func projectCash(tx *sql.Tx, u User, asOf time.Time, months int) (cashForecast, error) {
	return projectCashWithEstimates(tx, u, asOf, months, false, false)
}

func projectCashWithEstimates(tx *sql.Tx, u User, asOf time.Time, months int, useEstimates, includeCurrentMonth bool) (cashForecast, error) {
	base := asOf.Format(planningDate)
	startMonth := asOf.AddDate(0, 0, 1-asOf.Day())
	end := startMonth.AddDate(0, months, -1)
	from := asOf
	if !includeCurrentMonth {
		from = startMonth.AddDate(0, 1, 0)
	}
	accounts, err := accountsAt(tx, u, base)
	if err != nil {
		return cashForecast{}, err
	}
	var opening int64
	for _, account := range accounts {
		if account.Date <= base {
			opening += account.Balance
		}
	}
	events, err := loadCommitments(tx, u, end.Format(planningDate), false)
	if err != nil {
		return cashForecast{}, err
	}
	provisionExpenses := []plannedEvent{}
	for _, event := range events {
		if event.Source == "transaction" && event.Kind == "expense" && event.OwnerID == u.ID {
			provisionExpenses = append(provisionExpenses, event)
		}
	}
	recurringMonth := from.AddDate(0, 0, 1-from.Day())
	recurring, err := projectRecurring(tx, u, recurringMonth, end)
	if err != nil {
		return cashForecast{}, err
	}
	events = append(events, recurring...)
	financing, unscheduled, err := projectFinancing(tx, u, end)
	if err != nil {
		return cashForecast{}, err
	}
	events = append(events, financing...)
	reserves, err := readProvisions(tx, u, asOf)
	if err != nil {
		return cashForecast{}, err
	}
	for _, reserve := range reserves {
		if reserve.TransactionID == 0 && reserve.Due <= end.Format(planningDate) {
			events = append(events, plannedEvent{Source: "provision", ID: reserve.ID, Kind: "expense", Description: reserve.Name, Due: reserve.Due, Amount: reserve.Target})
		}
	}
	if !includeCurrentMonth {
		cutoff := from.Format(planningDate)
		events = slices.DeleteFunc(events, func(event plannedEvent) bool { return event.Due < cutoff })
	}
	events, missingIncome, err := applyRecurringShares(tx, u, base[:7], events, false)
	if err != nil {
		return cashForecast{}, err
	}
	cardEstimates, cardAverages, err := projectCardSpending(tx, u, asOf, startMonth, end)
	if err != nil {
		return cashForecast{}, err
	}
	events = append(events, cardEstimates...)
	if useEstimates {
		estimates, err := residualEstimates(tx, u, asOf, end, events, len(cardAverages) == 0)
		if err != nil {
			return cashForecast{}, err
		}
		for _, event := range estimates {
			if includeCurrentMonth || event.Due >= from.Format(planningDate) {
				events = append(events, event)
			}
		}
	}
	result := calculateCash(opening, events, reserves, asOf, from, end)
	result.ProvisionExpenses = provisionExpenses
	result.SharedIncomeMissing = missingIncome
	result.CardAverages = cardAverages
	result.MonthToDate, err = realizedCashMonth(tx, u, startMonth, asOf, opening)
	if err != nil {
		return cashForecast{}, err
	}
	result.Unscheduled = unscheduled
	result.GoalPlans, err = goalsInForecast(tx, u, result, from)
	result.Health = assessForecast(result, asOf)
	return result, err
}

func realizedCashMonth(tx *sql.Tx, u User, start, asOf time.Time, balance int64) (projectedPeriod, error) {
	month := projectedPeriod{Date: start.Format("2006-01"), Balance: balance}
	err := tx.QueryRow(`
WITH cash_accounts AS (
	SELECT id FROM accounts WHERE owner_id=? AND household_id=? AND archived=0
)
SELECT
	coalesce(sum(CASE WHEN
		(t.type='income' AND source.id IS NOT NULL) OR
		(t.type='transfer' AND source.id IS NULL AND destination.id IS NOT NULL)
		THEN t.amount_cents ELSE 0 END),0),
	coalesce(sum(CASE WHEN source.id IS NOT NULL AND
		(t.type='expense' OR (t.type='transfer' AND destination.id IS NULL))
		THEN t.amount_cents ELSE 0 END),0)
FROM transactions t
LEFT JOIN cash_accounts source ON source.id=t.account_id
LEFT JOIN cash_accounts destination ON destination.id=t.destination_id
WHERE t.owner_id=? AND t.household_id=? AND t.status='paid' AND t.paid_date BETWEEN ? AND ?`,
		u.ID, u.HouseholdID, u.ID, u.HouseholdID, start.Format(planningDate), asOf.Format(planningDate),
	).Scan(&month.Income, &month.Expense)
	return month, err
}

func calculateCash(opening int64, events []plannedEvent, reserves []provision, asOf, from, end time.Time) cashForecast {
	base := asOf.Format(planningDate)
	firstMonth := from.AddDate(0, 0, 1-from.Day())
	slices.SortStableFunc(events, func(a, b plannedEvent) int {
		return strings.Compare(a.Due, b.Due)
	})
	result := cashForecast{
		AsOf: base, Opening: opening, Minimum: opening, Events: events, Provisions: reserves,
		BudgetThrough: firstMonth.AddDate(0, 1, -1).Format(planningDate),
	}
	if opening < 0 {
		result.FirstNegative = base
	}
	byDay := map[string]projectedPeriod{}
	for i := range result.Events {
		event := &result.Events[i]
		event.CashDate = ""
		// Overdue income needs a confirmed date. Overdue expenses must remain covered.
		if event.Kind == "income" && event.Due < base {
			continue
		}
		event.CashDate = max(base, event.Due)
		day := byDay[event.CashDate]
		if event.Kind == "expense" {
			day.Expense += event.Amount
		} else {
			day.Income += event.Amount
			if event.Source == "expected_settlement" {
				day.ExpectedSettlement += event.Amount
			}
			if result.NextIncome == "" {
				result.NextIncome = event.CashDate
				result.BudgetThrough = event.CashDate
			}
		}
		byDay[event.CashDate] = day
	}
	balance := opening
	var month projectedPeriod
	for date := from; !date.After(end); date = date.AddDate(0, 0, 1) {
		key := date.Format(planningDate)
		day := byDay[key]
		balance += day.Income - day.Expense
		day.Date, day.Balance = key, balance
		result.Days = append(result.Days, day)
		if key <= result.BudgetThrough {
			result.Committed += day.Expense
		}
		if balance < 0 && result.FirstNegative == "" {
			result.FirstNegative = key
		}
		result.Minimum = min(result.Minimum, balance)
		month.Income += day.Income
		month.ExpectedSettlement += day.ExpectedSettlement
		month.Expense += day.Expense
		if date.AddDate(0, 0, 1).Month() != date.Month() {
			month.Date, month.Balance = key[:7], balance
			result.Months = append(result.Months, month)
			month = projectedPeriod{}
		}
	}
	covered := make(map[int64]int64)
	provisionCovered := make(map[int64]int64)
	for _, event := range result.Events {
		if event.Source == "transaction" && event.Kind == "expense" && event.CashDate <= result.BudgetThrough {
			covered[event.ID] = event.Amount
		}
		if event.Source == "provision" && event.CashDate <= result.BudgetThrough {
			provisionCovered[event.ID] = event.Amount
		}
	}
	for _, reserve := range reserves {
		result.Reserved += max(0, reserve.Reserved-covered[reserve.TransactionID]-provisionCovered[reserve.ID])
	}
	result.Available = opening - result.Committed - result.Reserved
	if result.NextIncome > base {
		income, _ := time.Parse(planningDate, result.NextIncome)
		days := int64(income.Sub(asOf) / (24 * time.Hour))
		limit := max(0, result.Available) / days
		result.DailyLimit = &limit
	}
	return result
}

func loadCommitments(tx *sql.Tx, u User, end string, includeSharedOrdinary bool) ([]plannedEvent, error) {
	rows, err := tx.Query(`
SELECT 'transaction',t.id,t.type,t.description,t.due_date,t.amount_cents,coalesce(t.category_id,0),t.competence
,t.owner_id,coalesce((r.shared=1 OR ?) AND t.visibility='household' AND t.type='expense',0),
CASE WHEN (SELECT sum(s.share_cents) FROM transaction_shares s WHERE s.transaction_id=t.id)=t.amount_cents
THEN (SELECT s.share_cents FROM transaction_shares s WHERE s.transaction_id=t.id AND s.participant_id=?) END
FROM transactions t JOIN accounts a ON a.id=t.account_id AND a.archived=0
LEFT JOIN recurring_rules r ON r.id=t.recurring_rule_id
WHERE (t.owner_id=? OR (r.shared=1 AND t.visibility='household' AND t.type='expense'))
  AND t.household_id=? AND t.status='pending' AND t.type IN ('income','expense')
  AND t.due_date<=? AND NOT EXISTS(SELECT 1 FROM card_installments l WHERE l.transaction_id=t.id)
UNION ALL
SELECT 'invoice',i.id,'expense',c.name,i.due_date,sum(l.amount_cents),0,i.reference_month,c.owner_id,0,NULL
FROM card_invoices i JOIN cards c ON c.id=i.card_id JOIN card_installments l ON l.invoice_id=i.id
LEFT JOIN transactions t ON t.id=l.transaction_id
WHERE c.owner_id=? AND c.household_id=? AND i.status='open' AND i.due_date<=?
  AND (t.id IS NULL OR t.status='pending')
GROUP BY i.id
ORDER BY 1,2`, includeSharedOrdinary, u.ID, u.ID, u.HouseholdID, end, u.ID, u.HouseholdID, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []plannedEvent{}
	for rows.Next() {
		var event plannedEvent
		if err := rows.Scan(&event.Source, &event.ID, &event.Kind, &event.Description, &event.Due, &event.Amount, &event.CategoryID, &event.Competence, &event.OwnerID, &event.Shared, &event.ManualShare); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func projectRecurring(tx *sql.Tx, u User, start, end time.Time) ([]plannedEvent, error) {
	rules, err := activeRules(tx, u, true)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT t.recurring_rule_id,t.competence FROM transactions t
JOIN recurring_rules r ON r.id=t.recurring_rule_id
WHERE (t.owner_id=? OR r.shared=1) AND t.household_id=? AND t.competence BETWEEN ? AND ?`,
		u.ID, u.HouseholdID, start.Format("2006-01"), end.Format("2006-01"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type occurrence struct {
		rule  int64
		month string
	}
	exists := map[occurrence]bool{}
	for rows.Next() {
		var item occurrence
		if err := rows.Scan(&item.rule, &item.month); err != nil {
			return nil, err
		}
		exists[item] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var events []plannedEvent
	for date := start; !date.After(end); date = date.AddDate(0, 1, 0) {
		month := date.Format("2006-01")
		for _, rule := range rules {
			if exists[occurrence{rule.ID, month}] {
				continue
			}
			due, scheduled := rule.scheduledDate(month)
			if scheduled && due >= rule.AccountDate {
				events = append(events, plannedEvent{
					Source: "recurring", ID: rule.ID, Kind: rule.Type, Description: rule.Description,
					Due: due, Amount: rule.amountAt(month), CategoryID: rule.CategoryID, Competence: month,
					OwnerID: rule.OwnerID, Shared: rule.Shared,
				})
			}
		}
	}
	return events, nil
}

func applyRecurringShares(tx *sql.Tx, u User, month string, events []plannedEvent, cashOutflow bool) ([]plannedEvent, bool, error) {
	var people []resident
	if slices.ContainsFunc(events, func(event plannedEvent) bool {
		return event.Shared && !event.ManualShare.Valid && (!cashOutflow || event.OwnerID == u.ID)
	}) {
		var err error
		if cashOutflow {
			people, err = latestConfirmedResidents(tx, u, month)
		} else {
			people, err = residents(tx, u, month)
		}
		if err != nil {
			return nil, false, err
		}
	}
	result := events[:0]
	var missing bool
	for _, event := range events {
		if event.Shared {
			if cashOutflow && event.OwnerID != u.ID {
				continue
			}
			event.FullAmount = event.Amount
			if event.ManualShare.Valid {
				event.Amount = event.ManualShare.Int64
			} else {
				shares, err := allocateSplit(event.Amount, people, "monthly_income_ratio", nil)
				if err != nil || shares == nil {
					missing = true
					if cashOutflow {
						result = append(result, event)
					}
					continue
				}
				event.Amount = shares[u.ID]
			}
			if cashOutflow {
				share := event.Amount
				event.PersonalShare = &share
				event.Amount = event.FullAmount
			}
		}
		result = append(result, event)
	}
	return result, missing, nil
}
