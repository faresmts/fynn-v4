package app

import (
	"cmp"
	"database/sql"
	"math/bits"
	"meu-financeiro/internal/domain"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (a *App) spendingProjection(w http.ResponseWriter, r *http.Request, u User) {
	months := 3
	if value := r.URL.Query().Get("months"); value != "" {
		months, _ = strconv.Atoi(value)
	}
	if months != 3 && months != 6 && months != 12 {
		fail(w, 400, "Escolha 3, 6 ou 12 meses.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		fail(w, 500, "Não foi possível abrir a projeção.")
		return
	}
	defer tx.Rollback()
	asOf, _ := time.Parse(planningDate, today())
	forecast, err := projectSpending(tx, u, asOf, months)
	if err != nil {
		fail(w, 500, "Não foi possível calcular a projeção.")
		return
	}
	reply(w, 200, forecast)
}

func projectSpending(tx *sql.Tx, u User, asOf time.Time, months int) (cashForecast, error) {
	base := asOf.Format(planningDate)
	start := asOf.AddDate(0, 0, 1-asOf.Day())
	end := start.AddDate(0, months+1, -1)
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
	events, err := loadCommitments(tx, u, end.Format(planningDate), true)
	if err != nil {
		return cashForecast{}, err
	}
	// Item-level projections replace the aggregate full value of invoices.
	ordinary := events[:0]
	for _, event := range events {
		if event.Source != "invoice" && (event.Kind != "expense" || (event.Competence >= base[:7] && event.Due >= start.Format(planningDate))) {
			ordinary = append(ordinary, event)
		}
	}
	recurrences, err := projectRecurring(tx, u, start.AddDate(0, 1, 0), end)
	if err != nil {
		return cashForecast{}, err
	}
	events, missing, err := applyRecurringShares(tx, u, base[:7], append(ordinary, recurrences...), true)
	if err != nil {
		return cashForecast{}, err
	}
	financing, unscheduled, err := projectFinancing(tx, u, end)
	if err != nil {
		return cashForecast{}, err
	}
	financing = slices.DeleteFunc(financing, func(event plannedEvent) bool {
		return event.Due < start.AddDate(0, 1, 0).Format(planningDate)
	})
	paidCardShares := make(map[string]int64)
	cardEvents, err := forecastCardItems(tx, u, asOf, start, end, paidCardShares)
	if err != nil {
		return cashForecast{}, err
	}
	events = append(append(events, financing...), cardEvents...)
	repasses, err := expectedSettlements(tx, u, start.AddDate(0, 1, 0), end, events, paidCardShares)
	if err != nil {
		return cashForecast{}, err
	}
	result := calculateCash(opening, append(events, repasses...), nil, asOf, asOf, end)
	if result.Events == nil {
		result.Events = []plannedEvent{}
	}
	result.MonthToDate, err = realizedCashMonth(tx, u, start, asOf, opening)
	if err != nil {
		return cashForecast{}, err
	}
	err = tx.QueryRow(`SELECT coalesce(sum(t.amount_cents),0)
 FROM settlements s JOIN transactions t ON t.id=s.receipt_transaction_id
 WHERE s.receiver_id=? AND s.household_id=? AND t.status='paid' AND t.paid_date BETWEEN ? AND ?`,
		u.ID, u.HouseholdID, start.Format(planningDate), base).Scan(&result.ReceivedSettlements)
	if err != nil {
		return cashForecast{}, err
	}
	result.SharedIncomeMissing = missing
	result.Unscheduled = unscheduled
	result.GoalPlans, err = goalsInForecast(tx, u, result, asOf)
	return result, err
}

type projectedCardItem struct {
	id, card, owner, amount                            int64
	month, due, status, merchant, purchased, seriesKey string
	number, total, dueDay                              int
	subscription, shared, cancelled, paid              bool
	cutoff                                             string
	savedShare                                         sql.NullInt64
}

type cardSeries struct {
	card  int64
	key   string
	start string
}

var installmentSuffix = regexp.MustCompile(`(?i)\s*[-·]?\s*(?:parcela|parc)\.?\s*\d+\s*(?:de|/)\s*\d+\s*$`)

func (item projectedCardItem) series() cardSeries {
	if item.seriesKey != "" && item.number > 0 && item.total > 1 {
		return cardSeries{card: item.card, key: item.seriesKey}
	}
	key := item.merchantKey()
	if item.total > 1 && item.number > 0 {
		// Legacy imports have no series ID. Match by merchant, original purchase
		// date and the implied first statement month.
		month, _ := time.Parse("2006-01", item.month)
		return cardSeries{item.card, key + "\x1f" + item.purchased, month.AddDate(0, 1-item.number, 0).Format("2006-01")}
	}
	return cardSeries{card: item.card, key: key}
}

func (item projectedCardItem) merchantKey() string {
	return strings.ToLower(strings.TrimSpace(installmentSuffix.ReplaceAllString(item.merchant, "")))
}

func forecastCardItems(tx *sql.Tx, u User, asOf, start, end time.Time, paidCardShares map[string]int64) ([]plannedEvent, error) {
	rows, err := tx.Query(`
SELECT l.id,c.id,c.owner_id,l.amount_cents,i.reference_month,i.due_date,i.status,l.description,l.purchase_date,
 coalesce(l.series_key,''),coalesce(l.installment_no,0),coalesce(l.installment_total,0),c.due_day,
 coalesce(l.subscription,lower(trim(k.name)) IN ('assinatura','assinaturas'),0),
 s.line_id IS NOT NULL,coalesce(t.status,'pending')='cancelled',coalesce(t.status,'pending')='paid',
 coalesce(i.closing_date,''), own.share_cents
FROM card_installments l JOIN card_invoices i ON i.id=l.invoice_id JOIN cards c ON c.id=i.card_id
 LEFT JOIN categories k ON k.id=l.category_id LEFT JOIN transactions t ON t.id=l.transaction_id
 LEFT JOIN shared_invoice_lines s ON s.line_id=l.id
 LEFT JOIN invoice_line_shares own ON own.line_id=l.id AND own.participant_id=?
WHERE c.household_id=? AND c.active=1 AND (c.owner_id=? OR s.line_id IS NOT NULL OR EXISTS (
 SELECT 1 FROM card_installments other JOIN card_invoices oi ON oi.id=other.invoice_id
 JOIN shared_invoice_lines si ON si.line_id=other.id WHERE oi.card_id=c.id
))
 AND i.reference_month<=?
ORDER BY i.reference_month,l.id`, u.ID, u.HouseholdID, u.ID, end.Format("2006-01"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []projectedCardItem
	type cardMonth struct {
		card  int64
		month string
	}
	closed := map[cardMonth]bool{}
	for rows.Next() {
		var item projectedCardItem
		if err := rows.Scan(&item.id, &item.card, &item.owner, &item.amount, &item.month, &item.due, &item.status, &item.merchant, &item.purchased,
			&item.seriesKey, &item.number, &item.total, &item.dueDay, &item.subscription, &item.shared, &item.cancelled, &item.paid, &item.cutoff, &item.savedShare); err != nil {
			return nil, err
		}
		closed[cardMonth{item.card, item.month}] = item.status != "open" || (item.cutoff != "" && item.cutoff <= asOf.Format(planningDate))
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// A future import may already contain the charge without the installment
	// flag. Match it only when one same-purchase series explains that amount.
	type purchaseKey struct {
		card, amount   int64
		merchant, date string
	}
	keyFor := func(item projectedCardItem) purchaseKey {
		return purchaseKey{item.card, item.amount, item.merchantKey(), item.purchased}
	}
	candidates := map[purchaseKey][]projectedCardItem{}
	for _, item := range items {
		if item.number > 0 && item.total > 1 && !item.cancelled && item.status != "cancelled" {
			key := keyFor(item)
			candidates[key] = append(candidates[key], item)
		}
	}
	identified := map[int64]cardSeries{}
	for _, item := range items {
		if item.total > 1 {
			continue
		}
		var matched cardSeries
		for _, earlier := range candidates[keyFor(item)] {
			if earlier.month >= item.month {
				continue
			}
			date, _ := time.Parse("2006-01", earlier.month)
			if item.month > date.AddDate(0, earlier.total-earlier.number, 0).Format("2006-01") {
				continue
			}
			series := earlier.series()
			if matched != (cardSeries{}) && matched != series {
				matched = cardSeries{}
				break
			}
			matched = series
		}
		if matched != (cardSeries{}) {
			identified[item.id] = matched
		}
	}
	seriesFor := func(item projectedCardItem) cardSeries {
		if series, ok := identified[item.id]; ok {
			return series
		}
		return item.series()
	}

	type seriesMonth struct {
		series cardSeries
		month  string
	}
	exists := map[seriesMonth]bool{}
	recent := map[cardSeries]projectedCardItem{}
	shares := map[cardSeries][]projectedCardItem{}
	latestSubscription := map[cardSeries]projectedCardItem{}
	current := start.Format("2006-01")
	for _, item := range items {
		series := seriesFor(item)
		exists[seriesMonth{series, item.month}] = true
		if item.status == "cancelled" || item.cancelled {
			// A cancelled latest installment stops extrapolation for that series.
			if item.total > 1 {
				recent[series] = item
			}
			if _, matched := identified[item.id]; !matched && item.total <= 1 && item.month <= current {
				latestSubscription[series] = item
			}
			continue
		}
		if item.shared {
			shares[series] = append(shares[series], item)
		}
		if item.total > 1 && item.number > 0 {
			seed, exists := recent[series]
			if item.month <= current || !exists || (seed.month > current && item.month < seed.month) {
				recent[series] = item
			}
		}
		if _, matched := identified[item.id]; !matched && item.month <= current && item.total <= 1 {
			latestSubscription[series] = item
		}
	}
	for series, item := range latestSubscription {
		if item.subscription && !item.cancelled && item.status != "cancelled" && item.month >= start.AddDate(0, -1, 0).Format("2006-01") {
			recent[series] = item
		}
	}

	peopleByMonth := map[string][]resident{}
	shareAmounts := map[int64]int64{}
	amountFor := func(item projectedCardItem, series cardSeries) (int64, error) {
		var basis projectedCardItem
		inherited := false
		for _, previous := range shares[series] {
			if previous.month < item.month {
				basis, inherited = previous, true
			}
		}
		if item.shared {
			basis, inherited = item, true
		}
		if !inherited {
			if item.owner != u.ID {
				return 0, nil
			}
			return item.amount, nil
		}
		share, found := shareAmounts[basis.id]
		if !found {
			if basis.savedShare.Valid {
				share = basis.savedShare.Int64
			} else {
				people, ok := peopleByMonth[basis.month]
				if !ok {
					var err error
					people, err = residents(tx, u, basis.month)
					if err != nil {
						return 0, err
					}
					peopleByMonth[basis.month] = people
				}
				split, err := allocateSplit(basis.amount, people, "monthly_income_ratio", nil)
				if err != nil {
					split, err = allocateSplit(basis.amount, people, "equal", nil)
				}
				if err != nil {
					return 0, err
				}
				share = split[u.ID]
			}
			shareAmounts[basis.id] = share
		}
		hi, lo := bits.Mul64(uint64(item.amount), uint64(share))
		part, _ := bits.Div64(hi, lo, uint64(basis.amount))
		// Assign rounding remainder to the other side when there are two residents.
		if u.ID == basis.owner && share != 0 && share != basis.amount && item.amount != basis.amount {
			hi, lo = bits.Mul64(uint64(item.amount), uint64(basis.amount-share))
			other, _ := bits.Div64(hi, lo, uint64(basis.amount))
			part = uint64(item.amount) - other
		}
		return int64(part), nil
	}
	events := []plannedEvent{}
	add := func(item projectedCardItem, series cardSeries, source string) error {
		if item.owner != u.ID {
			return nil
		}
		amount, err := amountFor(item, series)
		if err != nil {
			return err
		}
		events = append(events, plannedEvent{Source: source, ID: item.id, Kind: "expense", Description: item.merchant,
			Due: item.due, Amount: item.amount, Competence: item.month, PersonalShare: &amount})
		return nil
	}
	for _, item := range items {
		if item.owner != u.ID || item.cancelled || item.status == "cancelled" || item.month < current {
			continue
		}
		series := seriesFor(item)
		if item.status == "paid" || item.paid {
			if item.month == current {
				continue
			}
			share, err := amountFor(item, series)
			if err != nil {
				return nil, err
			}
			paidCardShares[item.month] += max(0, item.amount-share)
		} else if item.status == "open" && item.due >= start.Format(planningDate) && item.due <= end.Format(planningDate) {
			if err := add(item, series, "invoice"); err != nil {
				return nil, err
			}
		}
	}
	seeds := make([]projectedCardItem, 0, len(recent))
	for _, item := range recent {
		seeds = append(seeds, item)
	}
	slices.SortFunc(seeds, func(a, b projectedCardItem) int { return cmp.Compare(a.id, b.id) })
	for _, item := range seeds {
		series := seriesFor(item)
		if item.cancelled || item.status == "cancelled" {
			continue
		}
		source := "card_subscription"
		limit := end
		first := start.AddDate(0, 1, 0)
		if item.total > 1 {
			source = "card_installment"
			month, _ := time.Parse("2006-01", item.month)
			limit = minDate(end, month.AddDate(0, item.total-item.number, 0))
			if following := month.AddDate(0, 1, 0); following.After(first) {
				first = following
			}
		}
		day := item.dueDay
		if day == 0 {
			due, err := time.Parse(planningDate, item.due)
			if err != nil {
				return nil, err
			}
			day = due.Day()
		}
		for date := first; !date.After(limit); date = date.AddDate(0, 1, 0) {
			month := date.Format("2006-01")
			if exists[seriesMonth{series, month}] || closed[cardMonth{item.card, month}] {
				continue
			}
			due, err := domain.DueDate(month, day)
			if err != nil {
				return nil, err
			}
			projected := item
			projected.month, projected.due = month, due
			projected.shared = false
			if err := add(projected, series, source); err != nil {
				return nil, err
			}
		}
	}
	return events, nil
}

func minDate(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
