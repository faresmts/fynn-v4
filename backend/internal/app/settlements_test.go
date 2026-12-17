package app

import (
	"encoding/json"
	"testing"
)

func TestSettlementPostsPrivateReceiptAndReversesIt(t *testing.T) {
	f := setup(t)
	f.login("marina@test.local", "other-test-password")
	input := map[string]any{
		"sender_id": 2, "receiver_id": 1, "receiver_account_id": 3,
		"amount_cents": 137049, "month": "2020-11", "settled_on": "2020-12-16",
	}
	if w := f.request("POST", "/api/v1/settlements", input, ""); w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	input["receiver_account_id"] = 1
	w := f.request("POST", "/api/v1/settlements", input, "")
	var created struct{ ID int64 }
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &created) != nil || created.ID == 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	if duplicate := f.request("POST", "/api/v1/settlements", input, ""); duplicate.Code != 409 {
		t.Fatal(duplicate.Code, duplicate.Body.String())
	}

	checkTransactions := func(want int) []Transaction {
		t.Helper()
		w := f.request("GET", "/api/v1/transactions?month=2020-12", nil, "")
		var result struct{ Items []Transaction }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return result.Items
	}
	checkTransactions(0)
	f.login("alex@test.local", "strong-test-password")
	receipt := checkTransactions(1)[0]
	if !receipt.SettlementReceipt || receipt.Type != "income" || receipt.Status != "paid" ||
		receipt.Visibility != "private" || receipt.Amount != 137049 || receipt.AccountID != 1 ||
		receipt.Category != "Reembolso" || receipt.PaidDate == nil || *receipt.PaidDate != "2020-12-16" {
		t.Fatalf("invalid receipt: %+v", receipt)
	}
	if w := f.request("PATCH", "/api/v1/transactions/"+itoa(receipt.ID), map[string]any{"version": 1, "action": "cancel"}, ""); w.Code != 404 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := f.request("DELETE", "/api/v1/settlements/"+itoa(created.ID), nil, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	checkTransactions(0)
}

func TestSettlementLinksExistingReceiptWithoutChangingCash(t *testing.T) {
	f := setup(t)
	entry := expense()
	entry.Type = "income"
	entry.Amount = 150000
	category := int64(1)
	entry.CategoryID = &category
	receipt := f.create(entry, "existing-settlement-receipt")
	if _, err := f.db.Exec("INSERT INTO settlements(id,household_id,sender_id,receiver_id,amount_cents,month,settled_on,created_by) VALUES(1,1,2,1,150000,?,?,2)", entry.Competence, entry.Date); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/settlements/1/receipt"
	body := map[string]int64{"receipt_transaction_id": receipt}
	f.login("marina@test.local", "other-test-password")
	if w := f.request("PUT", path, body, ""); w.Code != 404 {
		t.Fatal(w.Code, w.Body.String())
	}
	f.login("alex@test.local", "strong-test-password")
	if w := f.request("PUT", path, body, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := f.request("PUT", path, body, ""); w.Code != 404 {
		t.Fatal(w.Code, w.Body.String())
	}
	checkBalance := func() {
		t.Helper()
		accounts, err := accountsAt(f.db, User{ID: 1, HouseholdID: 1}, today())
		if err != nil || len(accounts) == 0 || accounts[0].Balance != 250000 {
			t.Fatalf("unexpected cash after linking: %+v (%v)", accounts, err)
		}
	}
	checkBalance()
	if w := f.request("DELETE", "/api/v1/settlements/1", nil, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	checkBalance()
	newSettlement := map[string]any{
		"sender_id": 2, "receiver_id": 1, "receipt_transaction_id": receipt,
		"amount_cents": 150000, "month": entry.Competence,
	}
	if w := f.request("POST", "/api/v1/settlements", newSettlement, ""); w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	checkBalance()
}
