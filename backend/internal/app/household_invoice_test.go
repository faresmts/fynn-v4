package app

import (
	"encoding/json"
	"testing"
)

func TestHouseholdInvoiceSplit(t *testing.T) {
	f := setup(t)
	month := today()[:7]
	if _, err := f.db.Exec("INSERT INTO cards(id,household_id,owner_id,institution,name) VALUES(1,1,1,'picpay','A')"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO card_invoices(id,card_id,reference_month,due_date,total_cents) VALUES(1,1,?,?,10001)", month, today()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO card_installments(id,invoice_id,description,purchase_date,amount_cents) VALUES(1,1,'Mercado',?,10001)", today()); err != nil {
		t.Fatal(err)
	}
	bill := expense()
	bill.Visibility = "household"
	bill.Status = "pending"
	bill.PaidDate = nil
	bill.Amount = 2000
	ordinaryID := f.create(bill, "ordinary-household-bill")
	share := "/api/v1/invoice-lines/1/share"
	split := "/api/v1/invoice-lines/1/split"
	for i := 0; i < 2; i++ {
		if w := f.request("POST", share, nil, ""); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	var statementView statement
	w := f.request("GET", "/api/v1/cards/1/invoice?month="+month, nil, "")
	if json.Unmarshal(w.Body.Bytes(), &statementView) != nil || len(statementView.Lines) != 1 || !statementView.Lines[0].Shared || statementView.Due != 10001 {
		t.Fatal("incorrect invoice")
	}
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM transactions").Scan(&count); err != nil || count != 1 {
		t.Fatal("sharing posted a transaction")
	}
	f.login("marina@test.local", "other-test-password")
	if w := f.request("POST", share, nil, ""); w.Code != 404 {
		t.Fatal("non-owner shared a card purchase")
	}
	custom := map[string]any{"version": 1, "mode": "custom", "custom_cents": map[string]int{"1": 7001, "2": 3000}}
	if w := f.request("POST", split, custom, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := f.request("POST", split, custom, ""); w.Code != 409 {
		t.Fatal("stale split accepted")
	}
	if w := f.request("POST", "/api/v1/transactions/"+itoa(ordinaryID)+"/split", map[string]any{"version": 1, "mode": "equal"}, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	totals := func(paid int64) {
		t.Helper()
		w := f.request("GET", "/api/v1/dashboard?context=household&month="+month, nil, "")
		var v struct {
			Costs        []HouseholdExpense `json:"household_expenses"`
			Contributors []ContributorTotal `json:"contributors"`
			Totals       Totals             `json:"totals"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Costs) != 2 || len(v.Contributors) != 2 || v.Totals.Expense != 12001 {
			t.Fatal(w.Body.String())
		}
		if v.Contributors[0].PaidCents != paid || v.Contributors[0].ResponsibilityCents != 8001 || v.Contributors[1].ResponsibilityCents != 4000 {
			t.Fatal(v.Contributors)
		}
	}
	totals(0)
	f.login("alex@test.local", "strong-test-password")
	checkCards := func(due int64) {
		t.Helper()
		w := f.request("GET", "/api/v1/dashboard?month="+month, nil, "")
		var v struct {
			Cards []cardMonthTotal `json:"card_totals"`
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Cards) != 1 || v.Cards[0] != (cardMonthTotal{ID: 1, Purchases: 10001, Shared: 10001, Due: due}) {
			t.Fatal("resumo de cartões incorreto", v.Cards)
		}
	}
	checkCards(10001)
	if w := f.request("POST", "/api/v1/cards/1/invoice/pay", map[string]any{"month": month, "account_id": 1, "amount_cents": 10001}, ""); w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	totals(10001)
	checkCards(0)
}

func TestHouseholdContributionIncludesSettlementsForReferenceMonth(t *testing.T) {
	f := setup(t)
	x := expense()
	x.Visibility, x.Amount = "household", 602551
	x.Date, x.DueDate, x.Competence = "2020-11-11", "2020-11-11", "2020-11"
	x.PaidDate = &x.Date
	id := f.create(x, "settlement-contribution-test")
	if w := f.request("POST", "/api/v1/transactions/"+itoa(id)+"/split", map[string]any{
		"version": 1, "mode": "custom", "custom_cents": map[string]int{"1": 404287, "2": 198264},
	}, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, payment := range []struct {
		month       string
		amountCents int
	}{{"2020-11", 137049}, {"2020-12", 1000}} {
		w := f.request("POST", "/api/v1/settlements", map[string]any{
			"sender_id": 2, "receiver_id": 1, "receiver_account_id": 1, "amount_cents": payment.amountCents,
			"month": payment.month, "settled_on": "2020-12-16",
		}, "")
		if w.Code != 201 {
			t.Fatal(w.Code, w.Body.String())
		}
	}

	w := f.request("GET", "/api/v1/dashboard?context=household&month=2020-11", nil, "")
	var result struct {
		Contributors []ContributorTotal `json:"contributors"`
		Totals       Totals             `json:"totals"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Contributors) != 2 {
		t.Fatal(w.Code, w.Body.String())
	}
	receiver, sender := result.Contributors[0], result.Contributors[1]
	if sender.ResponsibilityCents != 198264 || sender.RepassedCents != 137049 || sender.BalanceCents != -61215 ||
		receiver.ReceivedCents != 137049 || receiver.BalanceCents != 61215 || result.Totals.Expense != 602551 {
		t.Fatalf("incorrect contribution after settlement: %+v", result)
	}
}

func TestSetInvoiceInstallment(t *testing.T) {
	f := setup(t)
	if _, err := f.db.Exec("INSERT INTO cards(id,household_id,owner_id,institution,name) VALUES(1,1,1,'picpay','A')"); err != nil {
		t.Fatal(err)
	}
	month := today()[:7]
	if _, err := f.db.Exec("INSERT INTO card_invoices(id,card_id,reference_month,due_date,total_cents) VALUES(1,1,?,?,1234)", month, today()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO card_installments(id,invoice_id,description,purchase_date,amount_cents,category_id) VALUES(1,1,'Teste',?,1234,5)", today()); err != nil {
		t.Fatal(err)
	}

	update := func(current, remaining any, status int) {
		t.Helper()
		w := f.request("PUT", "/api/v1/invoice-lines/1/installment", map[string]any{"current": current, "remaining": remaining}, "")
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	read := func() statementLine {
		t.Helper()
		w := f.request("GET", "/api/v1/cards/1/invoice?month="+month, nil, "")
		var invoice statement
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &invoice) != nil || len(invoice.Lines) != 1 ||
			invoice.Total != 1234 || invoice.Due != 1234 ||
			invoice.Lines[0].CategoryID == nil || *invoice.Lines[0].CategoryID != 5 {
			t.Fatal(w.Code, w.Body.String())
		}
		return invoice.Lines[0]
	}

	update(2, -1, 400)
	update(3, 7, 200)
	if line := read(); line.InstallmentNo == nil || *line.InstallmentNo != 3 || line.InstallmentTotal == nil || *line.InstallmentTotal != 10 {
		t.Fatalf("wrong installment: %+v", line)
	}
	f.login("marina@test.local", "other-test-password")
	update(nil, nil, 404)
	f.login("alex@test.local", "strong-test-password")
	update(nil, nil, 200)
	if line := read(); line.InstallmentNo != nil || line.InstallmentTotal != nil {
		t.Fatalf("installment was not removed: %+v", line)
	}
}
