package app

import (
	"net/http"
	"os"
	"path/filepath"
)

func (a *App) Handler(frontend string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		if e := a.DB.Ping(); e != nil {
			fail(w, 503, "Indisponível")
			return
		}
		reply(w, 200, map[string]string{"status": "ok"})
	})
	m.HandleFunc("GET /api/v1/config", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]bool{"demo": a.Demo}) })
	m.HandleFunc("POST /api/v1/registration/unlock", a.registration)
	m.HandleFunc("POST /api/v1/registration", a.registration)
	m.HandleFunc("POST /api/v1/password-reset", a.resetPassword)
	m.HandleFunc("POST /api/v1/sessions", a.login)
	m.HandleFunc("DELETE /api/v1/sessions/current", a.authenticated(a.logout))
	m.HandleFunc("GET /api/v1/me", a.authenticated(func(w http.ResponseWriter, r *http.Request, u User) { reply(w, 200, u) }))
	m.HandleFunc("GET /api/v1/accounts", a.authenticated(a.accounts))
	m.HandleFunc("GET /api/v1/savings", a.authenticated(a.savings))
	m.HandleFunc("POST /api/v1/savings", a.authenticated(a.createSavings))
	m.HandleFunc("PUT /api/v1/savings/{id}/balance", a.authenticated(a.saveSavingsBalance))
	m.HandleFunc("POST /api/v1/savings/{id}/deposits", a.authenticated(a.savingsDeposit))
	m.HandleFunc("POST /api/v1/accounts", a.authenticated(a.createAccount))
	m.HandleFunc("DELETE /api/v1/accounts/{id}", a.authenticated(a.deleteFinancialSource(false)))
	m.HandleFunc("POST /api/v1/utility-accounts/{service}/access", a.authenticated(a.utilityAccountAccess))
	m.HandleFunc("GET /api/v1/cards", a.authenticated(a.cards))
	m.HandleFunc("GET /api/v1/cards/{id}/invoice", a.authenticated(a.cardInvoice))
	m.HandleFunc("POST /api/v1/cards/{id}/invoice/pay", a.authenticated(a.payInvoice))
	m.HandleFunc("POST /api/v1/cards", a.authenticated(a.createCard))
	m.HandleFunc("DELETE /api/v1/cards/{id}", a.authenticated(a.deleteFinancialSource(true)))
	m.HandleFunc("PUT /api/v1/cards/{id}/schedule", a.authenticated(a.scheduleCard))
	m.HandleFunc("POST /api/v1/cards/{id}/purchases", a.authenticated(a.createCardPurchase))
	m.HandleFunc("GET /api/v1/categories", a.authenticated(a.categories))
	m.HandleFunc("POST /api/v1/categories", a.authenticated(a.createCategory))
	m.HandleFunc("GET /api/v1/transactions", a.authenticated(a.transactions))
	m.HandleFunc("POST /api/v1/transactions", a.authenticated(a.createTransaction))
	m.HandleFunc("PATCH /api/v1/transactions/{id}", a.authenticated(a.updateTransaction))
	m.HandleFunc("GET /api/v1/dashboard", a.authenticated(a.dashboard))
	m.HandleFunc("GET /api/v1/planning/forecast", a.authenticated(a.planningForecast))
	m.HandleFunc("GET /api/v1/planning/projection", a.authenticated(a.spendingProjection))
	m.HandleFunc("PUT /api/v1/planning/provisions", a.authenticated(a.saveProvision))
	m.HandleFunc("GET /api/v1/planning/insights", a.authenticated(a.planningInsights))
	m.HandleFunc("POST /api/v1/planning/insights", a.authenticated(a.planningInsights))
	m.HandleFunc("POST /api/v1/planning/simulate", a.authenticated(a.simulateCash))
	m.HandleFunc("GET /api/v1/planning/household", a.authenticated(a.planningHousehold))
	m.HandleFunc("POST /api/v1/planning/assistant", a.authenticated(a.planningAssistant))
	m.HandleFunc("POST /api/v1/integrations/telegram", a.telegramPlanning)
	m.HandleFunc("GET /api/v1/recurring-rules", a.authenticated(a.rules))
	m.HandleFunc("POST /api/v1/recurring-rules", a.authenticated(a.createRule))
	m.HandleFunc("DELETE /api/v1/recurring-rules/{id}", a.authenticated(a.deleteRule))
	m.HandleFunc("PATCH /api/v1/recurring-rules/{id}/sharing", a.authenticated(a.shareRule))
	m.HandleFunc("POST /api/v1/recurring-rules/generate", a.authenticated(a.generateRules))
	m.HandleFunc("PATCH /api/v1/settings", a.authenticated(a.settings))
	m.HandleFunc("GET /api/v1/sharing/income-snapshots", a.authenticated(a.incomeSnapshots))
	m.HandleFunc("POST /api/v1/sharing/income-snapshots", a.authenticated(a.saveIncomeSnapshot))
	m.HandleFunc("GET /api/v1/sharing/summary", a.authenticated(a.sharingSummary))
	m.HandleFunc("POST /api/v1/transactions/{id}/split", a.authenticated(a.splitExpense("transaction")))
	m.HandleFunc("POST /api/v1/invoice-lines/{id}/split", a.authenticated(a.splitExpense("invoice")))
	m.HandleFunc("PUT /api/v1/invoice-lines/{id}/installment", a.authenticated(a.setInvoiceInstallment))
	m.HandleFunc("PUT /api/v1/invoice-lines/{id}/subscription", a.authenticated(a.setInvoiceSubscription))
	m.HandleFunc("POST /api/v1/invoice-lines/{id}/share", a.authenticated(a.shareInvoiceLine))
	m.HandleFunc("GET /api/v1/settlements", a.authenticated(a.settlements))
	m.HandleFunc("GET /api/v1/settlements/receivers/{id}/accounts", a.authenticated(a.settlementAccounts))
	m.HandleFunc("POST /api/v1/settlements", a.authenticated(a.createSettlement))
	m.HandleFunc("DELETE /api/v1/settlements/{id}", a.authenticated(a.deleteSettlement))
	m.HandleFunc("GET /api/v1/goals", a.authenticated(a.goals))
	m.HandleFunc("GET /api/v1/financings", a.authenticated(a.financings))
	m.HandleFunc("POST /api/v1/financings", a.authenticated(a.createFinancing))
	m.HandleFunc("PUT /api/v1/financings/{id}/schedule", a.authenticated(a.scheduleFinancing))
	m.HandleFunc("POST /api/v1/financings/{id}/pay", a.authenticated(a.payFinancing))
	m.HandleFunc("DELETE /api/v1/financings/{id}/payments/{payment}", a.authenticated(a.deleteFinancingPayment))
	m.HandleFunc("GET /api/v1/fuel/forecast/{month}", a.authenticated(a.fuelForecast))
	m.HandleFunc("PUT /api/v1/fuel/forecast/{month}", a.authenticated(a.fuelForecast))
	m.HandleFunc("POST /api/v1/goals", a.authenticated(a.createGoal))
	m.HandleFunc("PUT /api/v1/goals/{id}/plan", a.authenticated(a.planGoal))
	m.HandleFunc("POST /api/v1/goals/{id}/contributions", a.authenticated(a.contributeGoal))
	m.HandleFunc("POST /api/v1/imports/csv", a.authenticated(a.csvImport(false)))
	m.HandleFunc("POST /api/v1/imports/csv/confirm", a.authenticated(a.csvImport(true)))
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "Recurso não encontrado.") })
	fs := http.FileServer(http.Dir(frontend))
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			fail(w, 405, "Método não permitido.")
			return
		}
		if _, e := os.Stat(filepath.Join(frontend, filepath.Clean("/"+r.URL.Path))); e != nil {
			http.ServeFile(w, r, filepath.Join(frontend, "index.html"))
			return
		}
		fs.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		w.Header().Set("Cache-Control", "no-store")
		m.ServeHTTP(w, r)
	})
}
