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
