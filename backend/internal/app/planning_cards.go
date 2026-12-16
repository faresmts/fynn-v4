package app

import (
	"database/sql"
	"meu-financeiro/internal/domain"
	"time"
)

type cardSpendingAverage struct {
	CardID  int64  `json:"card_id"`
	Name    string `json:"name"`
	Monthly int64  `json:"monthly_cents"`
	Months  int    `json:"sample_months"`
}

type cardForecastStatement struct {
	total  int64
	closed bool
}

type cardForecastHistory struct {
	cardSpendingAverage
	dueDay int
	total  int64
	future map[string]cardForecastStatement
}

func projectCardSpending(tx *sql.Tx, u User, asOf, start, end time.Time) ([]plannedEvent, []cardSpendingAverage, error) {
	current := start.Format("2006-01")
	base := asOf.Format(planningDate)
	rows, err := tx.Query(`
SELECT c.id,c.name,c.due_day,i.reference_month,i.due_date,coalesce(i.closing_date,''),i.status,
coalesce(sum(CASE WHEN coalesce(t.status,'pending')!='cancelled' THEN l.amount_cents ELSE 0 END),0)
FROM card_invoices i JOIN cards c ON c.id=i.card_id
LEFT JOIN card_installments l ON l.invoice_id=i.id
LEFT JOIN transactions t ON t.id=l.transaction_id
WHERE c.owner_id=? AND c.household_id=? AND c.active=1 AND i.status!='cancelled'
  AND i.reference_month BETWEEN ? AND ?
GROUP BY i.id
ORDER BY c.id,i.reference_month DESC`, u.ID, u.HouseholdID, start.AddDate(0, -3, 0).Format("2006-01"), end.Format("2006-01"))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	histories := []cardForecastHistory{}
	for rows.Next() {
		var id, total int64
		var name, month, due, closedOn, status string
		var day int
		if err := rows.Scan(&id, &name, &day, &month, &due, &closedOn, &status, &total); err != nil {
			return nil, nil, err
		}
		if len(histories) == 0 || histories[len(histories)-1].CardID != id {
			histories = append(histories, cardForecastHistory{
				cardSpendingAverage: cardSpendingAverage{CardID: id, Name: name},
				dueDay:              day, future: map[string]cardForecastStatement{},
			})
		}
		card := &histories[len(histories)-1]
		closed := status == "paid" || (closedOn != "" && closedOn <= base) || due <= base
		if month > current {
			card.future[month] = cardForecastStatement{total: total, closed: closed}
		} else if closed && card.Months < 3 {
			card.Months++
			card.total += total
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	events := []plannedEvent{}
	averages := []cardSpendingAverage{}
	for _, card := range histories {
		if card.Months == 0 {
			continue
		}
		samples := int64(card.Months)
		card.Monthly = (card.total + samples/2) / samples
		averages = append(averages, card.cardSpendingAverage)
		day := card.dueDay
		if day == 0 {
			day = 31
		}
		for date := start.AddDate(0, 1, 0); !date.After(end); date = date.AddDate(0, 1, 0) {
			month := date.Format("2006-01")
			statement := card.future[month]
			residual := card.Monthly - statement.total
			if statement.closed || residual <= 0 {
				continue
			}
			due, err := domain.DueDate(month, day)
			if err != nil {
				return nil, nil, err
			}
			events = append(events, plannedEvent{Source: "invoice_estimate", ID: card.CardID, Kind: "expense",
				Description: card.Name, Due: due, Amount: residual, Competence: month})
		}
	}
	return events, averages, nil
}
