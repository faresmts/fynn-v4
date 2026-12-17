package app

import (
	"testing"
	"time"
)

func TestSpendingProjectionCardSeriesAndShares(t *testing.T) {
	for _, marked := range []bool{true, false} {
		name := "marked"
		if !marked {
			name = "unmarked"
		}
		t.Run(name, func(t *testing.T) { testForecastCardSeries(t, marked) })
	}
}

func testForecastCardSeries(t *testing.T, marked bool) {
	f := setup(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO cards(id,household_id,owner_id,institution,name,due_day) VALUES(1,1,1,'picpay','Cartão',20)")
	for i, month := range []string{"2026-12", "2027-01"} {
		exec("INSERT INTO card_invoices(id,card_id,reference_month,due_date,total_cents) VALUES(?,1,?,?,0)", i+1, month, month+"-20")
	}
	exec(`INSERT INTO card_installments(id,invoice_id,description,purchase_date,amount_cents,installment_no,installment_total,subscription) VALUES
(1,1,'Curso - Parcela 8 de 10','2026-05-01',10000,8,10,1),
(2,2,'Curso - Parcela 9 de 10','2026-05-01',10000,9,10,1),
(3,1,'Streaming','2026-12-01',2000,NULL,NULL,1),
(4,2,'Streaming','2027-01-01',2000,NULL,NULL,NULL),
(5,1,'Mercado','2026-12-01',3000,NULL,NULL,NULL)`)
	exec(`INSERT INTO income_snapshots(household_id,user_id,month,income_cents,rule_mode,confirmed) VALUES
(1,1,'2026-12',7000,'monthly_income_ratio',1),(1,2,'2026-12',3000,'monthly_income_ratio',1)`)
	w := f.request("POST", "/api/v1/invoice-lines/1/share", nil, "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if !marked {
		exec("UPDATE card_installments SET installment_no=NULL,installment_total=NULL,subscription=NULL WHERE id=2")
	}
	exec("UPDATE income_snapshots SET income_cents=5000")
	exec(`INSERT INTO recurring_rules(household_id,owner_id,account_id,category_id,description,amount_cents,day,starts_on,shared)
VALUES(1,1,1,5,'Internet',6000,21,'2026-12',1)`)
	asOf, _ := time.Parse(planningDate, "2026-12-16")
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, expected := range []struct {
		user     int64
		expenses []int64
	}{
		{1, []int64{15000, 12000, 12000, 5000}},
		{2, []int64{6000, 6000, 6000, 3000}},
	} {
		result, err := projectSpending(tx, User{ID: expected.user, HouseholdID: 1}, asOf, 3)
		if err != nil || len(result.Months) != 4 {
			t.Fatalf("user %d forecast: %+v (%v)", expected.user, result.Months, err)
		}
		for i, want := range expected.expenses {
			if result.Months[i].Expense != want {
				t.Fatalf("user %d month %s: got %d, want %d", expected.user, result.Months[i].Date, result.Months[i].Expense, want)
			}
		}
	}
}
