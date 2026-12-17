package app

import (
	"encoding/json"
	"testing"
)

func TestSavingsDepositsAndMonthlyBalances(t *testing.T) {
	f := setup(t)
	request := func(method, path string, input any, status int) []byte {
		t.Helper()
		w := f.request(method, "/api/v1"+path, input, "")
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	request("POST", "/savings", map[string]any{"name": "Reserva", "kind": "investment"}, 201)
	request("POST", "/savings", map[string]any{"name": "FGTS", "kind": "manual"}, 201)
	deposit := map[string]any{"account_id": 1, "amount_cents": 2500, "request_key": "savings-deposit-test"}
	request("POST", "/savings/1/deposits", deposit, 201)
	request("POST", "/savings/1/deposits", deposit, 200)
	request("POST", "/savings/2/deposits", deposit, 404)
	for _, amount := range []int{1200, 1500} {
		request("PUT", "/savings/2/balance", map[string]any{"month": "2020-11", "amount_cents": amount}, 200)
	}
	var jars []savingsJar
	if err := json.Unmarshal(request("GET", "/savings", nil, 200), &jars); err != nil || len(jars) != 2 ||
		jars[0].Balance != 2500 || jars[1].Balance != 1500 || len(jars[1].History) != 1 {
		t.Fatalf("unexpected jars: %+v (%v)", jars, err)
	}
	var accounts []Account
	if err := json.Unmarshal(request("GET", "/accounts", nil, 200), &accounts); err != nil || len(accounts) != 2 || accounts[0].Balance != 97500 {
		t.Fatalf("unexpected accounts: %+v (%v)", accounts, err)
	}
	f.login("marina@test.local", "other-test-password")
	request("POST", "/savings/1/deposits", deposit, 404)
	request("PUT", "/savings/2/balance", map[string]any{"month": "2020-11", "amount_cents": 9999}, 404)
}
