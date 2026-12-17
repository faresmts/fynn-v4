package app

import (
	"database/sql"
	"errors"
	"time"
)

func latestConfirmedResidents(tx *sql.Tx, u User, through string) ([]resident, error) {
	var month string
	err := tx.QueryRow(`SELECT month FROM income_snapshots
 WHERE household_id=? AND month<=? AND confirmed=1
 GROUP BY month HAVING sum(income_cents)>0 AND count(*)=(SELECT count(*) FROM users WHERE household_id=?)
 ORDER BY month DESC LIMIT 1`, u.HouseholdID, through, u.HouseholdID).Scan(&month)
	if errors.Is(err, sql.ErrNoRows) {
		return residents(tx, u, through)
	}
	if err != nil {
		return nil, err
	}
	return residents(tx, u, month)
}

func expectedSettlements(tx *sql.Tx, u User, start, end time.Time, expenses []plannedEvent, paidCardShares map[string]int64) ([]plannedEvent, error) {
	firstMonth, lastMonth := start.Format("2006-01"), end.Format("2006-01")
	expected := make(map[string]int64)
	for month, share := range paidCardShares {
		expected[month] = share
	}
	for _, expense := range expenses {
		if expense.Kind == "expense" && expense.PersonalShare != nil && expense.Competence >= firstMonth && expense.Competence <= lastMonth {
			expected[expense.Competence] += max(0, expense.Amount-*expense.PersonalShare)
		}
	}

	// The card projector handles paid invoice items, including inherited shares.
	for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
		key := month.Format("2006-01")
		costs, _, err := householdBreakdownAt(tx, u, key)
		if err != nil {
			return nil, err
		}
		for _, cost := range costs {
			if share, ok := cost.Shares[u.ID]; ok && cost.Source == "transaction" && cost.OwnerID == u.ID && cost.Status == "paid" {
				expected[key] += max(0, cost.AmountCents-share)
			}
		}
	}

	rows, err := tx.Query(`SELECT month,sum(amount_cents) FROM settlements
 WHERE household_id=? AND receiver_id=? AND month BETWEEN ? AND ?
 GROUP BY month`, u.HouseholdID, u.ID, firstMonth, lastMonth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var month string
		var received int64
		if err := rows.Scan(&month, &received); err != nil {
			return nil, err
		}
		expected[month] -= received
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var result []plannedEvent
	for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
		key := month.Format("2006-01")
		if amount := expected[key]; amount > 0 {
			result = append(result, plannedEvent{Source: "expected_settlement", Kind: "income",
				Description: "Repasse previsto da casa", Due: month.AddDate(0, 1, -1).Format(planningDate),
				Amount: amount, Competence: key})
		}
	}
	return result, nil
}
