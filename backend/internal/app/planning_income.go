package app

import (
	"database/sql"
	"time"
)

func projectReferenceIncome(tx *sql.Tx, u User, asOf, start, end time.Time, scheduled []plannedEvent) ([]plannedEvent, error) {
	current := start.Format("2006-01")
	previous := start.AddDate(0, -1, 0).Format("2006-01")
	rows, err := tx.Query(`SELECT month,income_cents FROM income_snapshots
WHERE household_id=? AND user_id=? AND confirmed=1 AND month BETWEEN ? AND ?`,
		u.HouseholdID, u.ID, previous, end.Format("2006-01"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	references := map[string]int64{}
	for rows.Next() {
		var month string
		var income int64
		if err := rows.Scan(&month, &income); err != nil {
			return nil, err
		}
		references[month] = income
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(references) == 0 {
		return nil, nil
	}

	var received int64
	if err := tx.QueryRow(`SELECT coalesce(sum(t.amount_cents),0) FROM transactions t
JOIN accounts a ON a.id=t.account_id AND a.owner_id=t.owner_id AND a.archived=0
WHERE t.owner_id=? AND t.household_id=? AND t.type='income' AND t.status='paid'
AND t.paid_date BETWEEN ? AND ?`,
		u.ID, u.HouseholdID, start.Format(planningDate), asOf.Format(planningDate)).Scan(&received); err != nil {
		return nil, err
	}

	scheduledMonths := map[string]bool{}
	for _, event := range scheduled {
		if event.Kind == "income" {
			scheduledMonths[event.Due[:7]] = true
		}
	}
	latest := references[previous]
	var events []plannedEvent
	for date := start; !date.After(end); date = date.AddDate(0, 1, 0) {
		month := date.Format("2006-01")
		reference, confirmed := references[month]
		if confirmed {
			latest = reference
		}
		if scheduledMonths[month] || (month == current && !confirmed) {
			continue
		}
		amount := latest
		if month == current {
			amount -= received
		}
		if amount > 0 {
			events = append(events, plannedEvent{
				Source: "income_reference", Kind: "income", Description: "Renda mensal de referência",
				Due: date.AddDate(0, 1, -1).Format(planningDate), Amount: amount, Competence: month,
			})
		}
	}
	return events, nil
}
