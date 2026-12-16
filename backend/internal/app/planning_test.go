package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestPersonalCashForecastReconcilesCommitments(t *testing.T) {
	f := setup(t)
	_, err := f.db.Exec(`
INSERT INTO recurring_rules(id,household_id,owner_id,account_id,category_id,description,amount_cents,day,starts_on)
VALUES (1,1,1,1,5,'Energia',10000,31,'2026-01');
INSERT INTO transactions(id,household_id,owner_id,type,description,amount_cents,expected_cents,account_id,
 date,competence,due_date,status,visibility,recurring_rule_id,paid_date)
VALUES
 (1,1,1,'expense','Energia registrada',12000,10000,1,'2026-01-31','2026-01','2026-01-31','pending','private',1,NULL),
 (2,1,1,'income','Salário',30001,30001,1,'2026-02-03','2026-02','2026-02-03','pending','private',NULL,NULL),
 (3,1,1,'expense','Compra antiga vinculada',20000,20000,1,'2026-01-20','2026-01','2026-01-25','pending','private',NULL,NULL),
 (4,1,1,'expense','Conta vencida',30001,30001,1,'2026-01-20','2026-01','2026-01-20','pending','private',NULL,NULL),
 (5,1,2,'expense','Conta da outra pessoa',99999,99999,3,'2026-01-31','2026-01','2026-01-31','pending','private',NULL,NULL),
 (6,1,1,'expense','Já paga',1111,1111,1,'2026-01-20','2026-01','2026-01-20','paid','private',NULL,'2026-01-20'),
 (7,1,1,'income','Renda atrasada',40000,40000,1,'2026-01-20','2026-01','2026-01-20','pending','private',NULL,NULL);
INSERT INTO cards(id,household_id,owner_id,institution,name) VALUES (1,1,1,'nubank','Principal'),(2,1,2,'nubank','Privado');
INSERT INTO card_invoices(id,card_id,reference_month,due_date,total_cents,status) VALUES
 (1,1,'2026-01','2026-01-31',20000,'open'), (2,1,'2026-02','2026-02-05',60000,'paid'),
 (3,1,'2026-03','2026-03-05',60000,'open'), (4,2,'2026-01','2026-01-31',40000,'open');
INSERT INTO card_installments(invoice_id,description,purchase_date,amount_cents,transaction_id) VALUES
 (1,'Compra antiga','2026-01-20',20000,3), (2,'Compra liquidada','2026-01-25',60000,NULL),
 (3,'Compra futura','2026-01-25',60000,NULL), (4,'Compra privada','2026-01-20',40000,NULL);
`)
	if err != nil {
		t.Fatal(err)
	}
	asOf := time.Date(2026, 1, 25, 0, 0, 0, 0, time.UTC)
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	got, err := projectCashWithEstimates(tx, User{ID: 1, HouseholdID: 1}, asOf, 3, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Opening != 98889 || got.Committed != 62001 || got.Available != 36888 ||
		got.NextIncome != "2026-02-03" || got.DailyLimit == nil || *got.DailyLimit != 4098 {
		t.Fatalf("unexpected opening and budget: %+v", got)
	}
	wantMonths := []projectedPeriod{
		{Date: "2026-01", Income: 0, Expense: 62001, Balance: 36888},
		{Date: "2026-02", Income: 30001, Expense: 10000, Balance: 56889},
		{Date: "2026-03", Income: 0, Expense: 70000, Balance: -13111},
	}
	if len(got.Months) != len(wantMonths) {
		t.Fatalf("months: %+v", got.Months)
	}
	for i, want := range wantMonths {
		if got.Months[i] != want {
			t.Errorf("month %d: got %+v, want %+v", i, got.Months[i], want)
		}
	}
	if got.FirstNegative != "2026-03-05" || got.Minimum != -13111 || len(got.Days) != 66 {
		t.Fatalf("risk or daily horizon: first negative = %q, minimum = %d, days = %d",
			got.FirstNegative, got.Minimum, len(got.Days))
	}
	var februaryClamped bool
	for _, event := range got.Events {
		if event.Source == "recurring" && event.Due == "2026-02-28" {
			februaryClamped = true
		}
	}
	if !februaryClamped {
		t.Fatal("the recurring rule due on day 31 should use the last day of February")
	}
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM transactions").Scan(&count); err != nil || count != 7 {
		t.Fatalf("the forecast changed transactions: count = %d, err = %v", count, err)
	}
}

func TestPlanningForecastRoute(t *testing.T) {
	f := setup(t)
	if w := f.request("GET", "/api/v1/planning/forecast?months=3", nil, ""); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := f.request("GET", "/api/v1/planning/forecast?months=24", nil, ""); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code, w.Body.String())
	}
	f.cookie = nil
	if w := f.request("GET", "/api/v1/planning/forecast", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestScheduledIncomeAndAnnualExpensesInForecast(t *testing.T) {
	f := setup(t)
	const addRule = "/api/v1/recurring-rules"
	var incomeCategory int64
	if err := f.db.QueryRow("SELECT min(id) FROM categories WHERE type='income' AND household_id=1").Scan(&incomeCategory); err != nil {
		t.Fatal(err)
	}
	salary := Rule{
		Type: "income", Description: "Salário", Frequency: "monthly", Amount: 110000,
		Day: 15, AccountID: 1, CategoryID: incomeCategory, StartsOn: "2026-01", EndsOn: "2026-02-15",
	}
	insurance := Rule{
		Type: "expense", Description: "Seguro", Frequency: "annual", Amount: 80000,
		Day: 31, AccountID: 1, CategoryID: 5, StartsOn: "2026-02", EndsOn: "2027-02-28",
	}
	for _, rule := range []Rule{salary, insurance} {
		if w := f.request("POST", addRule, rule, ""); w.Code != http.StatusCreated {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	invalid := salary
	invalid.EndsOn = "2026-01-14"
	if w := f.request("POST", addRule, invalid, ""); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code, w.Body.String())
	}
	invalid = salary
	invalid.CategoryID = insurance.CategoryID
	if w := f.request("POST", addRule, invalid, ""); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code, w.Body.String())
	}

	asOf := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	load := func() cashForecast {
		t.Helper()
		tx, err := f.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		forecast, err := projectCashWithEstimates(tx, User{ID: 1, HouseholdID: 1}, asOf, 3, false, true)
		if err != nil {
			t.Fatal(err)
		}
		return forecast
	}
	before := load()
	if before.NextIncome != "2026-01-15" || len(before.Events) != 3 {
		t.Fatalf("unexpected projected occurrences: %+v", before.Events)
	}
	if before.Months[0].Income != 110000 || before.Months[0].Expense != 0 ||
		before.Months[1].Income != 110000 || before.Months[1].Expense != 80000 ||
		before.Months[2].Income != 0 || before.Months[2].Expense != 0 {
		t.Fatalf("unexpected monthly totals: %+v", before.Months)
	}
	for _, month := range []string{"2026-01", "2026-02", "2026-02", "2026-03", "2027-02", "2028-02"} {
		if w := f.request("POST", addRule+"/generate", map[string]string{"month": month}, ""); w.Code != http.StatusOK {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	after := load()
	if !slices.Equal(before.Months, after.Months) || len(after.Events) != len(before.Events) {
		t.Fatalf("generated transactions altered totals: %+v, %+v", after.Months, after.Events)
	}
	for _, event := range after.Events {
		if event.Source != "transaction" {
			t.Fatalf("generated transaction did not replace projected event: %+v", event)
		}
	}
	var incomes, expenses int
	if err := f.db.QueryRow(`SELECT sum(type='income'),sum(type='expense') FROM transactions
WHERE status='pending' AND recurring_rule_id IS NOT NULL`).Scan(&incomes, &expenses); err != nil || incomes != 2 || expenses != 2 {
		t.Fatalf("generated transactions: %d incomes, %d expenses, err = %v", incomes, expenses, err)
	}
}

func TestPersonalCashForecastShowsRealizedCurrentMonth(t *testing.T) {
	f := setup(t)
	_, err := f.db.Exec(`
INSERT INTO accounts(id,household_id,owner_id,name,kind,opening_cents,opening_date,archived)
VALUES (4,1,1,'Liquidação do cartão','checking',0,'2020-01-01',1);
INSERT INTO transactions(household_id,owner_id,type,description,amount_cents,expected_cents,account_id,destination_id,
 date,competence,due_date,status,visibility,paid_date)
VALUES
 (1,1,'income','Receita recebida neste mês',200000,200000,1,NULL,'2025-12-30','2025-12','2026-01-05','paid','private','2026-01-05'),
 (1,1,'expense','Conta compartilhada paga',44000,50000,1,NULL,'2026-01-08','2026-01','2026-01-08','paid','household','2026-01-08'),
 (1,1,'transfer','Entre contas próprias',30000,30000,1,2,'2026-01-09','2026-01','2026-01-09','paid','private','2026-01-09'),
 (1,1,'transfer','Pagamento de fatura',12000,12000,1,4,'2026-01-10','2026-01','2026-01-10','paid','private','2026-01-10'),
 (1,1,'expense','Cobrança pendente',50000,50000,1,NULL,'2026-01-24','2026-01','2026-01-24','pending','private',NULL),
 (1,1,'expense','Pendente desde dezembro',35000,35000,1,NULL,'2025-12-20','2025-12','2025-12-20','pending','private',NULL),
 (1,1,'expense','Despesa de fevereiro',12500,12500,1,NULL,'2026-02-12','2026-02','2026-02-12','pending','private',NULL),
 (1,1,'income','Receita de fevereiro',40000,40000,1,NULL,'2026-02-05','2026-02','2026-02-05','pending','private',NULL),
 (1,2,'expense','Conta paga pela outra pessoa',90000,90000,3,NULL,'2026-01-11','2026-01','2026-01-11','paid','household','2026-01-11');
`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	asOf := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	forecast, err := projectCash(tx, User{ID: 1, HouseholdID: 1}, asOf, 3)
	if err != nil {
		t.Fatal(err)
	}
	if want := (projectedPeriod{Date: "2026-01", Income: 200000, Expense: 56000, Balance: 244000}); forecast.MonthToDate != want {
		t.Fatalf("realized month = %+v, want %+v", forecast.MonthToDate, want)
	}
	if len(forecast.Months) != 2 || forecast.Days[0].Date != "2026-02-01" || len(forecast.Events) != 2 {
		t.Fatalf("unexpected projection horizon: months=%+v, events=%+v", forecast.Months, forecast.Events)
	}
	if forecast.Minimum != 244000 || forecast.FirstNegative != "" || forecast.Health.NextMonthCost != 12500 || len(forecast.ProvisionExpenses) != 3 {
		t.Fatalf("unexpected forecast totals: minimum=%d, negative date=%q, next month cost=%d, selectable expenses=%d",
			forecast.Minimum, forecast.FirstNegative, forecast.Health.NextMonthCost, len(forecast.ProvisionExpenses))
	}
	if want := (projectedPeriod{Date: "2026-02", Income: 40000, Expense: 12500, Balance: 271500}); forecast.Months[0] != want {
		t.Fatalf("forecast month = %+v, want %+v", forecast.Months[0], want)
	}
}

func TestSharedRecurrenceProjectsCurrentIncomeSharesBeforeAndAfterGeneration(t *testing.T) {
	f := setup(t)
	asOf, err := time.Parse(planningDate, today())
	if err != nil {
		t.Fatal(err)
	}
	current := asOf.Format("2006-01")
	next := asOf.AddDate(0, 0, 1-asOf.Day()).AddDate(0, 1, 0).Format("2006-01")
	if _, err := f.db.Exec(`INSERT INTO income_snapshots(household_id,user_id,month,income_cents,confirmed)
VALUES (1,1,?,600000,1),(1,2,?,300000,1)`, current, current); err != nil {
		t.Fatal(err)
	}
	const rules = "/api/v1/recurring-rules"
	rule := Rule{Description: "Aluguel", Amount: 180000, Day: 10, AccountID: 1, CategoryID: 5, StartsOn: next, Shared: true}
	w := f.request("POST", rules, rule, "")
	var created struct {
		ID int64 `json:"id"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.ID < 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	assertExpense := func(userID int64, amount int64, source string) {
		t.Helper()
		tx, err := f.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		result, err := projectCash(tx, User{ID: userID, HouseholdID: 1}, asOf, 3)
		if err != nil {
			t.Fatal(err)
		}
		if result.SharedIncomeMissing || result.Months[0].Expense != amount {
			t.Fatalf("user %d: month=%+v, missing=%v", userID, result.Months[0], result.SharedIncomeMissing)
		}
		if len(result.Events) == 0 || result.Events[0].Amount != amount ||
			result.Events[0].Source != source || result.Events[0].FullAmount != rule.Amount {
			t.Fatalf("user %d: unexpected events %+v", userID, result.Events)
		}
	}
	assertExpense(1, 120000, "recurring")
	assertExpense(2, 60000, "recurring")

	if w = f.request("POST", rules+"/generate", map[string]string{"month": next}, ""); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	assertExpense(1, 120000, "transaction")
	assertExpense(2, 60000, "transaction")
	if _, err := f.db.Exec(`UPDATE income_snapshots SET income_cents=600000 WHERE user_id=2 AND month=?`, current); err != nil {
		t.Fatal(err)
	}
	assertExpense(1, 90000, "transaction")

	app := New(f.db, "", false, false)
	user := User{ID: 2, HouseholdID: 1}
	costs, _, err := app.householdBreakdown(user, next)
	if err != nil || len(costs) != 1 || costs[0].AmountCents != rule.Amount || costs[0].Shares[2] != 90000 {
		t.Fatalf("household costs: %+v, err=%v", costs, err)
	}
	items, err := app.transactionList(user, next, "personal")
	if err != nil || len(items) != 1 || items[0].PersonalShare == nil || *items[0].PersonalShare != 90000 || items[0].AccountID != 0 {
		t.Fatalf("partner transactions: %+v, err=%v", items, err)
	}
	path := rules + "/" + itoa(created.ID) + "/sharing"
	f.login("marina@test.local", "other-test-password")
	if w = f.request("PATCH", path, map[string]bool{"shared": false}, ""); w.Code != http.StatusNotFound {
		t.Fatal(w.Code, w.Body.String())
	}
	f.login("alex@test.local", "strong-test-password")
	if w = f.request("PATCH", path, map[string]bool{"shared": false}, ""); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	costs, _, err = app.householdBreakdown(user, next)
	if err != nil || len(costs) != 0 {
		t.Fatalf("private costs were visible: %+v, err=%v", costs, err)
	}
}

func TestForecastAddsOnlyUncoveredCardAverage(t *testing.T) {
	f := setup(t)
	_, err := f.db.Exec(`
INSERT INTO cards(id,household_id,owner_id,institution,name,due_day) VALUES
(1,1,1,'nubank','Cartão A',10),(2,1,1,'picpay','Cartão B',20),(3,1,2,'nubank','Outro titular',10);
INSERT INTO card_invoices(id,card_id,reference_month,due_date,total_cents,status) VALUES
(1,1,'2026-08','2026-08-10',900000,'paid'),
(2,1,'2026-09','2026-09-10',900000,'paid'),
(3,1,'2026-10','2026-10-10',290000,'paid'),
(4,1,'2026-11','2026-11-10',310000,'paid'),
(5,1,'2026-12','2026-12-10',300000,'paid'),
(6,2,'2026-11','2026-11-20',100000,'paid'),
(7,2,'2026-12','2026-12-20',200000,'open'),
(8,1,'2027-01','2027-01-10',200000,'open'),
(9,2,'2027-01','2027-01-20',100000,'open'),
(10,1,'2027-02','2027-02-10',200000,'paid'),
(11,3,'2026-11','2026-11-10',900000,'paid');
INSERT INTO card_installments(invoice_id,description,purchase_date,amount_cents,category_id)
SELECT id,'Compra',reference_month||'-01',total_cents,5 FROM card_invoices;
`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	asOf := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	for _, useEstimates := range []bool{false, true} {
		forecast, err := projectCashWithEstimates(tx, User{ID: 1, HouseholdID: 1}, asOf, 3, useEstimates, false)
		if err != nil {
			t.Fatal(err)
		}
		wantAverages := []cardSpendingAverage{
			{CardID: 1, Name: "Cartão A", Monthly: 300000, Months: 3},
			{CardID: 2, Name: "Cartão B", Monthly: 100000, Months: 1},
		}
		if !slices.Equal(forecast.CardAverages, wantAverages) {
			t.Fatalf("card history: got %+v, want %+v", forecast.CardAverages, wantAverages)
		}
		if forecast.Months[0].Expense != 400000 || forecast.Months[1].Expense != 100000 || forecast.Health.MonthlyFloor != 300000 {
			t.Fatalf("card exposure: months=%+v, known=%d", forecast.Months, forecast.Health.MonthlyFloor)
		}
		var estimated int
		for _, event := range forecast.Events {
			if event.Source == "invoice_estimate" {
				estimated++
				if event.Amount != 100000 || (event.Due != "2027-01-10" && event.Due != "2027-02-20") {
					t.Fatalf("unexpected card estimate %+v", event)
				}
			}
		}
		if estimated != 2 {
			t.Fatalf("expected two residual estimates, got %d", estimated)
		}
	}
}
