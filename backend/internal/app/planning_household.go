package app

import (
	"database/sql"
	"meu-financeiro/internal/domain"
	"net/http"
	"strconv"
	"time"
)

type householdPeriod struct {
	Month        string `json:"month"`
	Income       int64  `json:"reference_income_cents"`
	Pending      int64  `json:"pending_cents"`
	OwnShare     int64  `json:"own_share_cents"`
	Adjusted     *int64 `json:"adjusted_share_cents"`
	Net          int64  `json:"net_settlement_cents"`
	AllConfirmed bool   `json:"all_confirmed"`
}

func (a *App) planningHousehold(w http.ResponseWriter, r *http.Request, u User) {
	first, _ := time.Parse("2006-01", today()[:7])
	var changed *int64
	if value := r.URL.Query().Get("own_income_cents"); value != "" {
		amount, err := strconv.ParseInt(value, 10, 64)
		if err != nil || amount < 0 || amount > domain.MaxCents {
			fail(w, 400, "Confira o valor da renda simulada.")
			return
		}
		changed = &amount
	}
	tx, err := a.DB.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		fail(w, 500, "Não foi possível abrir o planejamento da casa.")
		return
	}
	defer tx.Rollback()
	out := make([]householdPeriod, 0, 12)
	for offset := range 12 {
		month := first.AddDate(0, offset, 0).Format("2006-01")
		period, err := householdForecastPeriod(tx, u, month, changed)
		if err != nil {
			fail(w, 500, "Não foi possível projetar as despesas compartilhadas.")
			return
		}
		out = append(out, period)
	}
	reply(w, 200, out)
}

func householdForecastPeriod(tx *sql.Tx, u User, month string, changed *int64) (householdPeriod, error) {
	result := householdPeriod{Month: month, AllConfirmed: true}
	people, err := residents(tx, u, month)
	if err != nil {
		return result, err
	}
	for i, person := range people {
		result.AllConfirmed = result.AllConfirmed && person.Confirmed
		if person.Confirmed {
			result.Income += person.Income
		}
		if changed != nil && person.ID == u.ID {
			people[i].Income = *changed
			people[i].Confirmed = true
		}
	}
	costs, _, err := householdBreakdownAt(tx, u, month)
	if err != nil {
		return result, err
	}
	var paid, responsibility, adjusted int64
	canAdjust := changed != nil
	for _, expense := range costs {
		own := expense.Shares[u.ID]
		result.OwnShare += own
		adjusted += own
		if expense.Status == "paid" {
			responsibility += own
			if expense.OwnerID == u.ID {
				paid += expense.AmountCents
			}
			continue
		}
		result.Pending += expense.AmountCents
		if changed != nil && expense.Mode == "monthly_income_ratio" {
			newShares, err := allocateSplit(expense.AmountCents, people, expense.Mode, nil)
			if err != nil {
				canAdjust = false
			} else {
				adjusted += newShares[u.ID] - own
			}
		}
	}
	if canAdjust {
		result.Adjusted = &adjusted
	}
	var sent, received int64
	err = tx.QueryRow(`SELECT
coalesce(sum(CASE WHEN sender_id=? THEN amount_cents END),0),
coalesce(sum(CASE WHEN receiver_id=? THEN amount_cents END),0)
FROM settlements WHERE household_id=? AND month=?`, u.ID, u.ID, u.HouseholdID, month).Scan(&sent, &received)
	result.Net = paid - responsibility + sent - received
	return result, err
}

type plannedGoal struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Deadline     string `json:"deadline"`
	Remaining    int64  `json:"remaining_cents"`
	Monthly      int64  `json:"monthly_cents"`
	ExpectedDate string `json:"expected_month,omitempty"`
}

func goalsInForecast(tx *sql.Tx, u User, forecast cashForecast, asOf time.Time) ([]plannedGoal, error) {
	rows, err := tx.Query(`SELECT g.id,g.name,g.deadline,g.target_cents,
coalesce((SELECT sum(c.amount_cents) FROM goal_contributions c WHERE c.goal_id=g.id AND c.contributed_on<=?),0)
FROM goals g WHERE g.owner_id=? AND g.household_id=? AND g.archived=0 AND g.deadline IS NOT NULL
ORDER BY g.priority DESC,g.deadline,g.id`, forecast.AsOf, u.ID, u.HouseholdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := []plannedGoal{}
	room := make([]int64, len(forecast.Months))
	for i, month := range forecast.Months {
		room[i] = max(0, min(month.Balance-forecast.Reserved, month.Income-month.Expense))
	}
	for rows.Next() {
		var plan plannedGoal
		var target, saved int64
		if err := rows.Scan(&plan.ID, &plan.Name, &plan.Deadline, &target, &saved); err != nil {
			return nil, err
		}
		plan.Remaining = max(0, target-saved)
		due, err := time.Parse(planningDate, plan.Deadline)
		if err != nil {
			return nil, err
		}
		months := int64(max(1, (due.Year()-asOf.Year())*12+int(due.Month())-int(asOf.Month())+1))
		plan.Monthly = (plan.Remaining + months - 1) / months
		outstanding := plan.Remaining
		for i, month := range forecast.Months {
			if outstanding == 0 {
				break
			}
			allocated := min(outstanding, min(room[i], plan.Monthly))
			room[i] -= allocated
			outstanding -= allocated
			if outstanding == 0 {
				plan.ExpectedDate = month.Date
			}
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}
