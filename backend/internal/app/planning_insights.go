package app

import (
	"database/sql"
	"encoding/json"
	"meu-financeiro/internal/domain"
	"net/http"
	"slices"
	"time"
)

type categoryEstimate struct {
	ID      int64  `json:"category_id"`
	Name    string `json:"category"`
	Method  string `json:"method"`
	Samples int    `json:"samples"`
	Cents   int64  `json:"predicted_cents"`
	Error   int64  `json:"mae_cents"`
	Actual  int64  `json:"actual_cents"`
	Anomaly bool   `json:"anomaly"`
}

type categorySnapshot struct {
	ID         int64              `json:"id,omitempty"`
	AsOf       string             `json:"as_of"`
	Month      string             `json:"month"`
	Categories []categoryEstimate `json:"categories"`
}

type observedMonth struct {
	cost map[int64]int64
}

func categoryHistory(tx *sql.Tx, u User, start, end string, includeCards bool) (map[string]observedMonth, map[int64]string, error) {
	rows, err := tx.Query(`
SELECT t.competence,CASE WHEN t.type='income' THEN 0 ELSE coalesce(t.category_id,0) END,coalesce(c.name,''),t.amount_cents
FROM transactions t LEFT JOIN categories c ON c.id=t.category_id
WHERE t.owner_id=? AND t.household_id=? AND t.status='paid' AND t.type IN ('income','expense')
  AND t.competence BETWEEN ? AND ? AND NOT EXISTS(SELECT 1 FROM card_installments l WHERE l.transaction_id=t.id)
UNION ALL
SELECT i.reference_month,coalesce(l.category_id,0),coalesce(c.name,''),l.amount_cents
FROM card_installments l JOIN card_invoices i ON i.id=l.invoice_id JOIN cards card ON card.id=i.card_id
LEFT JOIN categories c ON c.id=l.category_id LEFT JOIN transactions t ON t.id=l.transaction_id
WHERE ? AND card.owner_id=? AND card.household_id=? AND i.reference_month BETWEEN ? AND ?
AND i.status!='cancelled' AND (i.status='paid' AND coalesce(t.status,'pending')!='cancelled' OR t.status='paid')`,
		u.ID, u.HouseholdID, start, end, includeCards, u.ID, u.HouseholdID, start, end)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	months := map[string]observedMonth{}
	names := map[int64]string{}
	for rows.Next() {
		var month, label string
		var category, cents int64
		if err := rows.Scan(&month, &category, &label, &cents); err != nil {
			return nil, nil, err
		}
		observation, ok := months[month]
		if !ok {
			observation = observedMonth{cost: map[int64]int64{}}
			months[month] = observation
		}
		if category > 0 {
			observation.cost[category] += cents
			names[category] = label
		}
	}
	return months, names, rows.Err()
}

func statistics(method string, values []int64) int64 {
	last := values[max(0, len(values)-6):]
	switch method {
	case "mediana":
		ordered := slices.Clone(last)
		slices.Sort(ordered)
		return (ordered[(len(ordered)-1)/2] + ordered[len(ordered)/2]) / 2
	case "sazonal":
		return values[len(values)-12]
	case "tendência":
		half := len(last) / 2
		first, second := statistics("média móvel", last[:half]), statistics("média móvel", last[half:])
		return max(0, last[len(last)-1]+(second-first)/int64(half))
	}
	var total, weights int64
	for i, value := range last {
		weight := int64(1)
		if method == "média ponderada" {
			weight = int64(i + 1)
		}
		total += value * weight
		weights += weight
	}
	return total / weights
}

func absolute(v int64) int64 { return max(v, -v) }

func estimateCategory(values []int64) (string, int64, int64) {
	methods := []string{"média móvel", "média ponderada", "mediana"}
	start := max(3, len(values)-6)
	if start >= 6 {
		methods = append(methods, "tendência")
	}
	if start >= 12 {
		methods = append(methods, "sazonal")
	}
	bestModel := methods[0]
	var bestError int64
	for i, model := range methods {
		var sum int64
		for n := start; n < len(values); n++ {
			sum += absolute(statistics(model, values[:n]) - values[n])
		}
		if i == 0 || sum < bestError {
			bestError, bestModel = sum, model
		}
	}
	return bestModel, statistics(bestModel, values), bestError / int64(len(values)-start)
}

func categoryForecast(tx *sql.Tx, u User, base time.Time, month string, includeCards bool) (categorySnapshot, error) {
	out := categorySnapshot{Month: month, AsOf: base.Format(planningDate), Categories: []categoryEstimate{}}
	current := base.AddDate(0, 0, 1-base.Day())
	target, _ := time.Parse("2006-01", month)
	cutoff := minMonth(current, target)
	start := cutoff.AddDate(0, -30, 0)
	history, names, err := categoryHistory(tx, u, start.Format("2006-01"), month, includeCards)
	if err != nil {
		return out, err
	}
	for id, name := range names {
		first := cutoff
		for date := cutoff.AddDate(0, -1, 0); !date.Before(start); date = date.AddDate(0, -1, 0) {
			if _, exists := history[date.Format("2006-01")]; !exists {
				break
			}
			first = date
		}
		values := []int64{}
		seen := false
		for date := first; date.Before(cutoff); date = date.AddDate(0, 1, 0) {
			value := history[date.Format("2006-01")].cost[id]
			seen = seen || value != 0
			if seen {
				values = append(values, value)
			}
		}
		x := categoryEstimate{ID: id, Name: name, Samples: len(values), Actual: history[month].cost[id]}
		if len(values) >= 4 {
			x.Method, x.Cents, x.Error = estimateCategory(values)
			x.Anomaly = x.Actual-x.Cents > max(2*x.Error, max(x.Cents/4, 100))
		}
		out.Categories = append(out.Categories, x)
	}
	slices.SortFunc(out.Categories, func(a, b categoryEstimate) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return out, nil
}

func minMonth(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (a *App) planningInsights(w http.ResponseWriter, r *http.Request, u User) {
	base, _ := time.Parse(planningDate, today())
	month := r.URL.Query().Get("month")
	if month == "" {
		month = base.Format("2006-01")
	}
	if !domain.Month(month) {
		fail(w, 400, "Confira o mês da previsão.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível abrir as previsões.")
		return
	}
	defer tx.Rollback()
	current, err := categoryForecast(tx, u, base, month, true)
	if err != nil {
		fail(w, 500, "Não foi possível calcular as estimativas.")
		return
	}
	if r.Method == http.MethodPost {
		if month < current.AsOf[:7] {
			fail(w, 400, "Salve previsões para o mês atual ou um mês futuro.")
			return
		}
		data, err := json.Marshal(current.Categories)
		if err == nil {
			err = tx.QueryRow(`INSERT INTO planning_category_forecasts(owner_id,as_of,month,predictions)
VALUES(?,?,?,?) RETURNING id`, u.ID, current.AsOf, month, data).Scan(&current.ID)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			fail(w, 500, "Não foi possível salvar a previsão.")
			return
		}
		reply(w, 201, current)
		return
	}
	history := []categorySnapshot{}
	rows, err := tx.Query(`SELECT id,as_of,predictions FROM planning_category_forecasts
WHERE owner_id=? AND month=? ORDER BY id DESC LIMIT 30`, u.ID, month)
	if err != nil {
		fail(w, 500, "Não foi possível ler as previsões salvas.")
		return
	}
	defer rows.Close()
	actual := map[int64]int64{}
	for _, estimate := range current.Categories {
		actual[estimate.ID] = estimate.Actual
	}
	for rows.Next() {
		item := categorySnapshot{Month: month}
		var data []byte
		if err = rows.Scan(&item.ID, &item.AsOf, &data); err != nil || json.Unmarshal(data, &item.Categories) != nil {
			fail(w, 500, "Não foi possível ler as previsões salvas.")
			return
		}
		for i := range item.Categories {
			x := &item.Categories[i]
			x.Actual = actual[x.ID]
			x.Anomaly = x.Method != "" && x.Actual-x.Cents > max(2*x.Error, max(x.Cents/4, 100))
		}
		history = append(history, item)
	}
	if rows.Err() != nil {
		fail(w, 500, "Não foi possível ler as previsões salvas.")
		return
	}
	reply(w, 200, map[string]any{"current": current, "saved": history})
}

type estimateBucket struct {
	month    string
	category int64
}

func residualEstimates(tx *sql.Tx, u User, base, end time.Time, events []plannedEvent, includeCards bool) ([]plannedEvent, error) {
	start := base.AddDate(0, 0, 1-base.Day())
	current := start.Format("2006-01")
	history, err := categoryForecast(tx, u, base, current, includeCards)
	if err != nil {
		return nil, err
	}
	covered := map[estimateBucket]int64{}
	for _, event := range events {
		if event.Kind == "expense" && event.CategoryID != 0 {
			covered[estimateBucket{event.Competence, event.CategoryID}] += max(event.Amount, event.FullAmount)
		}
	}
	rows, err := tx.Query(`
SELECT i.reference_month,l.category_id,sum(l.amount_cents) FROM card_installments l
JOIN card_invoices i ON i.id=l.invoice_id JOIN cards c ON c.id=i.card_id
LEFT JOIN transactions t ON t.id=l.transaction_id
WHERE ? AND c.owner_id=? AND c.household_id=? AND i.status='open' AND i.reference_month BETWEEN ? AND ?
AND l.category_id IS NOT NULL AND coalesce(t.status,'pending')='pending' GROUP BY 1,2`,
		includeCards, u.ID, u.HouseholdID, current, end.Format("2006-01"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var bucket estimateBucket
		var amount int64
		if err := rows.Scan(&bucket.month, &bucket.category, &amount); err != nil {
			return nil, err
		}
		covered[bucket] += amount
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := []plannedEvent{}
	for date := start; !date.After(end); date = date.AddDate(0, 1, 0) {
		month := date.Format("2006-01")
		due := date.AddDate(0, 1, -1).Format(planningDate)
		for _, estimate := range history.Categories {
			// Financing contracts supply their own explicit schedule.
			if estimate.Method == "" || estimate.Name == "Financiamentos" {
				continue
			}
			amount := estimate.Cents - covered[estimateBucket{month, estimate.ID}]
			if month == current {
				amount -= estimate.Actual
			}
			if amount > 0 {
				result = append(result, plannedEvent{Source: "estimate", ID: estimate.ID, Kind: "expense",
					Description: estimate.Name, Due: due, Amount: amount, CategoryID: estimate.ID, Competence: month})
			}
		}
	}
	return result, nil
}

type forecastHealth struct {
	NinetyDayBalance *int64 `json:"ninety_day_balance_cents"`
	NextMonthIncome  int64  `json:"next_month_income_cents"`
	NextMonthCost    int64  `json:"next_month_cost_cents"`
	CommitmentBps    *int64 `json:"commitment_bps"`
	SavingsBps       *int64 `json:"savings_bps"`
	RunwayTenths     *int64 `json:"runway_tenths"`
	MonthlyFloor     int64  `json:"next_month_known_commitments_cents"`
}

func assessForecast(forecast cashForecast, asOf time.Time) forecastHealth {
	var health forecastHealth
	ninetyDays := asOf.AddDate(0, 0, 90).Format(planningDate)
	for _, day := range forecast.Days {
		if day.Date == ninetyDays {
			balance := day.Balance
			health.NinetyDayBalance = &balance
			break
		}
	}
	nextMonth := asOf.AddDate(0, 0, 1-asOf.Day()).AddDate(0, 1, 0).Format("2006-01")
	index := slices.IndexFunc(forecast.Months, func(month projectedPeriod) bool { return month.Date == nextMonth })
	if index < 0 {
		return health
	}
	next := forecast.Months[index]
	health.NextMonthIncome = next.Income
	health.NextMonthCost = next.Expense
	for _, event := range forecast.Events {
		if event.Kind == "expense" && event.Source != "estimate" && event.Source != "invoice_estimate" && len(event.CashDate) >= 7 && event.CashDate[:7] == next.Date {
			health.MonthlyFloor += event.Amount
		}
	}
	if next.Income > 0 {
		commitment := health.MonthlyFloor * 10000 / next.Income
		savings := (next.Income - next.Expense) * 10000 / next.Income
		health.CommitmentBps, health.SavingsBps = &commitment, &savings
	}
	if health.MonthlyFloor > 0 {
		runway := max(0, forecast.Opening-forecast.Reserved) * 10 / health.MonthlyFloor
		health.RunwayTenths = &runway
	}
	return health
}
