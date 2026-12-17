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
	exec(`INSERT INTO settlements(household_id,sender_id,receiver_id,amount_cents,month,settled_on,created_by)
VALUES(1,2,1,1000,'2026-12','2026-12-04',2),(1,2,1,1000,'2027-01','2026-12-05',2)`)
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
		repasses []int64
	}{
		{1, []int64{15000, 18000, 18000, 8000}, []int64{0, 5000, 6000, 3000}},
		{2, []int64{0, 0, 0, 0}, []int64{0, 0, 0, 0}},
	} {
		result, err := projectSpending(tx, User{ID: expected.user, HouseholdID: 1}, asOf, 3)
		if err != nil || len(result.Months) != 4 {
			t.Fatalf("user %d forecast: %+v (%v)", expected.user, result.Months, err)
		}
		for i, want := range expected.expenses {
			month := result.Months[i]
			if month.Expense != want || month.ExpectedSettlement != expected.repasses[i] || month.Income != month.ExpectedSettlement {
				t.Fatalf("user %d month %+v: want expenses %d and expected settlement %d", expected.user, month, want, expected.repasses[i])
			}
		}
	}
	if _, err := tx.Exec("UPDATE card_invoices SET status='paid' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	result, err := projectSpending(tx, User{ID: 1, HouseholdID: 1}, asOf, 3)
	if err != nil {
		t.Fatal(err)
	}
	current, future := result.Months[0], result.Months[1]
	if current.Balance != result.Opening-15000 || future.Expense != 6000 || future.ExpectedSettlement != 5000 || future.Balance != current.Balance-1000 {
		t.Fatalf("paid invoice should contribute only the outstanding future settlement: current=%+v future=%+v", current, future)
	}
}

func TestSpendingProjectionReportsRealizedCashWithoutCountingItTwice(t *testing.T) {
	f := setup(t)
	received := "2026-12-05"
	if _, err := f.db.Exec(`INSERT INTO transactions(household_id,owner_id,type,description,amount_cents,expected_cents,account_id,date,competence,due_date,status,paid_date,visibility)
VALUES(1,1,'income','Recebido',30000,30000,1,'2026-11-30','2026-11','2026-11-30','paid',?,'private'),
(1,1,'expense','Pago',12000,12000,1,'2026-11-30','2026-11','2026-11-30','paid',?,'private'),
(1,1,'expense','Pendente anterior',9000,9000,1,'2026-11-21','2026-11','2026-11-21','pending',NULL,'private'),
(1,1,'expense','A pagar',2000,2000,1,'2026-12-21','2026-12','2026-12-21','pending',NULL,'private'),
(1,1,'income','A receber',5000,5000,1,'2026-12-20','2026-12','2026-12-20','pending',NULL,'private')`, received, received); err != nil {
		t.Fatal(err)
	}
	asOf, _ := time.Parse(planningDate, "2026-12-16")
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	forecast, err := projectSpending(tx, User{ID: 1, HouseholdID: 1}, asOf, 3)
	if err != nil {
		t.Fatal(err)
	}
	if forecast.MonthToDate.Date != "2026-12" || forecast.MonthToDate.Income != 30000 ||
		forecast.MonthToDate.Expense != 12000 || forecast.Opening != 118000 ||
		forecast.Months[0].Income != 5000 || forecast.Months[0].Expense != 2000 || forecast.Months[0].Balance != 121000 {
		t.Fatalf("unexpected current month: received=%+v opening=%d projected=%+v", forecast.MonthToDate, forecast.Opening, forecast.Months[0])
	}
}
