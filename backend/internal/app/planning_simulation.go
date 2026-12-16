package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"meu-financeiro/internal/domain"
	"net/http"
	"slices"
	"time"
)

type simulationInput struct {
	Kind          string `json:"kind"`
	StartsOn      string `json:"starts_on"`
	Total         int64  `json:"total_cents"`
	DownPayment   int64  `json:"down_payment_cents"`
	Periods       int    `json:"periods"`
	CardID        int64  `json:"card_id"`
	MonthlyStress int64  `json:"monthly_stress_cents"`
	IncludeFuel   bool   `json:"include_fuel"`
	UseEstimates  bool   `json:"use_estimates"`
	Quantity      int64  `json:"quantity_thousandths"`
}

type simulationMonth struct {
	Month       string `json:"month"`
	Base        int64  `json:"base_cents"`
	Optimistic  int64  `json:"optimistic_cents"`
	Realistic   int64  `json:"realistic_cents"`
	Pessimistic int64  `json:"pessimistic_cents"`
	Risk        *int   `json:"risk_bps"`
}

func (a *App) simulateCash(w http.ResponseWriter, r *http.Request, u User) {
	var in simulationInput
	if !decode(w, r, &in) {
		return
	}
	base := today()
	asOf, _ := time.Parse(planningDate, base)
	end := asOf.AddDate(0, 12, -asOf.Day())
	if !domain.Date(in.StartsOn) || in.StartsOn < base || in.StartsOn > end.Format(planningDate) ||
		in.Periods < 1 || in.Periods > 60 || in.MonthlyStress < 0 || in.MonthlyStress > domain.MaxCents ||
		in.Total < 0 || in.Total > domain.MaxCents || in.DownPayment < 0 || in.DownPayment > in.Total || in.CardID < 0 ||
		(in.Kind != "purchase" && in.Kind != "recurring" && in.Kind != "income_loss" && in.Kind != "consumption") ||
		(in.Kind != "income_loss" && in.Total == 0) ||
		(in.Kind == "consumption" && (in.Quantity < 1 || in.Quantity > 100_000_000 || in.Total > 10_000_000)) ||
		(in.Kind != "purchase" && (in.DownPayment != 0 || in.CardID != 0)) {
		fail(w, 400, "Confira as datas, valores e a forma de pagamento da simulação.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		fail(w, 500, "Não foi possível abrir a simulação.")
		return
	}
	defer tx.Rollback()
	baseline, err := projectCashWithEstimates(tx, u, asOf, 12, in.UseEstimates, true)
	if err != nil {
		fail(w, 500, "Não foi possível calcular o cenário de referência.")
		return
	}
	events, committedBeyond, err := applySimulation(tx, u, baseline.Events, in, end)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 400, "Configure fechamento e vencimento do cartão antes de simular.")
		return
	}
	if err != nil {
		fail(w, 500, "Não foi possível calcular a simulação.")
		return
	}
	if in.IncludeFuel {
		fuel, err := fuelEvents(tx, u, base, end.Format(planningDate))
		if err != nil {
			fail(w, 500, "Não foi possível consultar o consumo de combustível.")
			return
		}
		events = append(events, fuel...)
	}
	realistic := calculateCash(baseline.Opening, slices.Clone(events), baseline.Provisions, asOf, asOf, end)
	out := make([]simulationMonth, len(realistic.Months))
	var band int64
	for i, month := range realistic.Months {
		band += in.MonthlyStress
		out[i] = simulationMonth{Month: month.Date, Base: baseline.Months[i].Balance,
			Optimistic: month.Balance + band, Realistic: month.Balance, Pessimistic: month.Balance - band}
	}
	if in.MonthlyStress > 0 {
		// Independent uniform monthly shocks are a user-defined assumption, not historical probabilities.
		const trials = 1000
		random := rand.New(rand.NewPCG(7, 19))
		count := make([]int, len(out))
		for range trials {
			var variation int64
			for i, month := range out {
				variation += random.Int64N(2*in.MonthlyStress+1) - in.MonthlyStress
				if month.Realistic+variation < 0 {
					count[i]++
				}
			}
		}
		for i, n := range count {
			result := n * 10000 / trials
			out[i].Risk = &result
		}
	}
	goalPlans, err := goalsInForecast(tx, u, realistic, asOf)
	if err != nil {
		fail(w, 500, "Não foi possível estimar o impacto nas metas.")
		return
	}
	reply(w, 200, map[string]any{
		"goal_plans": goalPlans,
		"months":     out, "first_negative_date": realistic.FirstNegative, "minimum_cents": realistic.Minimum,
		"available_cents": realistic.Available, "baseline_available_cents": baseline.Available,
		"beyond_horizon_cents": committedBeyond,
	})
}

func applySimulation(tx *sql.Tx, u User, original []plannedEvent, in simulationInput, end time.Time) ([]plannedEvent, int64, error) {
	events := slices.Clone(original)
	date, _ := time.Parse(planningDate, in.StartsOn)
	month := date.AddDate(0, 0, 1-date.Day())
	if in.Kind == "income_loss" {
		cutoff := month.AddDate(0, in.Periods, 0).Format(planningDate)
		for i := range events {
			event := &events[i]
			if event.Kind == "income" && event.Due >= in.StartsOn && event.Due < cutoff {
				event.Amount = max(0, event.Amount-in.Total)
				if in.Total == 0 {
					event.Amount = 0
				}
			}
		}
		return slices.DeleteFunc(events, func(event plannedEvent) bool { return event.Amount == 0 }), 0, nil
	}
	day := date.Day()
	if in.CardID > 0 {
		var closing int
		if err := tx.QueryRow(`SELECT due_day,closing_day FROM cards WHERE id=? AND owner_id=? AND household_id=? AND due_day>0 AND closing_day>0`,
			in.CardID, u.ID, u.HouseholdID).Scan(&day, &closing); err != nil {
			return nil, 0, err
		}
		var err error
		month, err = purchaseStatementMonth(date, day, closing)
		if err != nil {
			return nil, 0, err
		}
	}
	add := func(description, due string, amount int64) {
		if amount > 0 {
			events = append(events, plannedEvent{Source: "simulation", Kind: "expense", Description: description, Due: due, Amount: amount})
		}
	}
	add("Entrada", in.StartsOn, in.DownPayment)
	var beyond int64
	for i := range in.Periods {
		target := month.AddDate(0, i, 0)
		amount := in.Total
		if in.Kind == "consumption" {
			amount = (in.Total*in.Quantity + 500) / 1000
		}
		if in.Kind == "purchase" {
			remaining, periods := in.Total-in.DownPayment, int64(in.Periods)
			amount = remaining / periods
			if int64(i) < remaining%periods {
				amount++
			}
		}
		if target.After(end) {
			beyond += amount
			continue
		}
		due, err := domain.DueDate(target.Format("2006-01"), day)
		if err != nil {
			return nil, 0, err
		}
		add("Despesa simulada", due, amount)
	}
	return events, beyond, nil
}

func fuelEvents(tx *sql.Tx, u User, base, end string) ([]plannedEvent, error) {
	rows, err := tx.Query(`SELECT month,inputs FROM fuel_forecasts WHERE owner_id=? AND month BETWEEN ? AND ? ORDER BY month`, u.ID, base[:7], end[:7])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []plannedEvent{}
	for rows.Next() {
		var month string
		var data []byte
		if err := rows.Scan(&month, &data); err != nil {
			return nil, err
		}
		var inputs forecastInputs
		if err := json.Unmarshal(data, &inputs); err != nil {
			return nil, err
		}
		if inputs.Efficiency <= 0 {
			continue
		}
		var distance float64
		for _, route := range inputs.Routes {
			multiplier := 1
			if route.RoundTrip {
				multiplier = 2
			}
			distance += route.Distance * float64(route.Trips*multiplier)
		}
		amount := math.Round(distance / inputs.Efficiency * inputs.Price * 100)
		if amount <= 0 || amount > float64(domain.MaxCents) {
			continue
		}
		due, err := domain.DueDate(month, 31)
		if err != nil {
			return nil, err
		}
		events = append(events, plannedEvent{Source: "fuel", Kind: "expense", Description: "Combustível estimado pelo consumo", Due: due, Amount: int64(amount)})
	}
	return events, rows.Err()
}
