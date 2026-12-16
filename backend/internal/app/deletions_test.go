package app

import "testing"

func TestDeleteFinancialSources(t *testing.T) {
	f := setup(t)
	month := today()[:7]
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	request := func(method, path string, input any, status int) {
		t.Helper()
		if w := f.request(method, "/api/v1"+path, input, ""); w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
	}
	count := func(query string, expected int) {
		t.Helper()
		var actual int
		if err := f.db.QueryRow(query).Scan(&actual); err != nil || actual != expected {
			t.Fatalf("%s: got %d, want %d (%v)", query, actual, expected, err)
		}
	}

	exec("INSERT INTO cards(id,household_id,owner_id,institution,name) VALUES(1,1,1,'picpay','Cartão')")
	exec("INSERT INTO card_invoices(id,card_id,reference_month,due_date,total_cents) VALUES(1,1,?,?,10001)", month, today())
	exec("INSERT INTO card_installments(id,invoice_id,description,purchase_date,amount_cents) VALUES(1,1,'Mercado',?,10001)", today())
	request("POST", "/invoice-lines/1/share", nil, 200)
	request("POST", "/invoice-lines/1/split", map[string]any{"version": 1, "mode": "equal"}, 200)

	bill := expense()
	bill.Visibility = "household"
	id := f.create(bill, "account-delete-test")
	request("POST", "/transactions/"+itoa(id)+"/split", map[string]any{"version": 1, "mode": "equal"}, 200)

	exec("INSERT INTO recurring_rules(household_id,owner_id,account_id,category_id,description,amount_cents,day,starts_on) VALUES(1,1,1,5,'Fixa',100,1,?)", today())
	request("POST", "/cards/1/invoice/pay", map[string]any{"month": month, "account_id": 1, "amount_cents": 10001}, 201)
	request("DELETE", "/accounts/3", nil, 404)
	f.login("marina@test.local", "other-test-password")
	request("DELETE", "/cards/1", nil, 404)
	f.login("alex@test.local", "strong-test-password")

	request("DELETE", "/accounts/1", nil, 200)
	request("DELETE", "/accounts/1", nil, 404)
	count("SELECT count(*) FROM transactions", 0)
	count("SELECT count(*) FROM recurring_rules", 0)
	count("SELECT count(*) FROM transaction_shares", 0)
	count("SELECT count(*) FROM idempotency", 0)
	count("SELECT count(*) FROM card_invoices WHERE status='open' AND payment_transaction_id IS NULL", 1)
	count("SELECT count(*) FROM invoice_line_shares", 2)

	request("POST", "/cards/1/invoice/pay", map[string]any{"month": month, "account_id": 2, "amount_cents": 10001}, 201)
	request("DELETE", "/cards/1", nil, 200)
	for _, table := range []string{"transactions", "cards", "card_invoices", "card_installments", "shared_invoice_lines", "invoice_line_shares"} {
		count("SELECT count(*) FROM "+table, 0)
	}
	count("SELECT count(*) FROM accounts WHERE id IN (2,3)", 2)
	count("SELECT count(*) FROM accounts", 2)
}
