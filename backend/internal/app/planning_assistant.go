package app

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func planningIntent(question string) string {
	text := strings.ToLower(question)
	switch {
	case strings.Contains(text, "meta"):
		return "metas"
	case strings.Contains(text, "risco"), strings.Contains(text, "negativo"):
		return "risco"
	case strings.Contains(text, "gasto"), strings.Contains(text, "compromisso"):
		return "compromissos"
	case strings.Contains(text, "saldo"), strings.Contains(text, "livre"):
		return "saldo"
	default:
		return ""
	}
}

func localPlanningIntent(ctx context.Context, model, question string) string {
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	data, _ := json.Marshal(map[string]any{
		"model": model, "stream": false,
		"format": map[string]any{"type": "object", "properties": map[string]any{
			"intent": map[string]any{"type": "string", "enum": []string{"metas", "risco", "compromissos", "saldo", "indefinido"}},
		}, "required": []string{"intent"}},
		"messages": []message{
			{Role: "system", Content: "Classifique a pergunta como metas, risco de saldo negativo, compromissos, saldo livre ou indefinido. Retorne apenas o campo intent. Não calcule valores."},
			{Role: "user", Content: question},
		},
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:11434/api/chat", bytes.NewReader(data))
	if err != nil {
		return ""
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	var output struct {
		Message message `json:"message"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&output) != nil {
		return ""
	}
	var result struct {
		Intent string `json:"intent"`
	}
	if json.Unmarshal([]byte(output.Message.Content), &result) != nil {
		return ""
	}
	switch result.Intent {
	case "metas", "risco", "compromissos", "saldo":
		return result.Intent
	}
	return ""
}

func amountBRL(cents int64) string {
	if cents < 0 {
		return "-" + amountBRL(-cents)
	}
	return fmt.Sprintf("R$ %d,%02d", cents/100, cents%100)
}

func planningAnswer(forecast cashForecast, intent string) string {
	switch intent {
	case "saldo":
		return fmt.Sprintf("Saldo livre até %s: %s.", forecast.BudgetThrough, amountBRL(forecast.Available))
	case "compromissos":
		return fmt.Sprintf("Compromissos até %s: %s. Reservas ainda fora desses compromissos: %s.",
			forecast.BudgetThrough, amountBRL(forecast.Committed), amountBRL(forecast.Reserved))
	case "risco":
		if forecast.FirstNegative == "" {
			return fmt.Sprintf("O saldo projetado para os próximos 12 meses permanece igual ou acima de zero. Menor saldo: %s.", amountBRL(forecast.Minimum))
		}
		return fmt.Sprintf("Primeiro saldo negativo projetado em %s. Menor saldo no horizonte: %s.",
			forecast.FirstNegative, amountBRL(forecast.Minimum))
	case "metas":
		var open, atRisk int
		for _, goal := range forecast.GoalPlans {
			if goal.Remaining > 0 {
				open++
				if goal.ExpectedDate == "" || goal.ExpectedDate > goal.Deadline[:7] {
					atRisk++
				}
			}
		}
		return fmt.Sprintf("%d meta(s) com prazo e saldo a cumprir. %d sem conclusão prevista dentro do prazo.", open, atRisk)
	default:
		return "Consulte saldo livre, compromissos, risco de saldo negativo ou metas com prazo."
	}
}

func (a *App) planningAnswerFor(ctx context.Context, u User, intent string) (string, error) {
	if intent == "" {
		return planningAnswer(cashForecast{}, ""), nil
	}
	tx, err := a.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	base, _ := time.Parse(planningDate, today())
	forecast, err := projectCash(tx, u, base, 12)
	if err != nil {
		return "", err
	}
	return planningAnswer(forecast, intent), nil
}

func (a *App) planningAssistant(w http.ResponseWriter, r *http.Request, u User) {
	var in struct {
		Question string `json:"question"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !textValid(in.Question, 400) {
		fail(w, 400, "Informe uma pergunta de até 400 caracteres.")
		return
	}
	intent := planningIntent(in.Question)
	if model := os.Getenv("MF_OLLAMA_MODEL"); model != "" && intent == "" {
		intent = localPlanningIntent(r.Context(), model, in.Question)
	}
	answer, err := a.planningAnswerFor(r.Context(), u, intent)
	if err != nil {
		fail(w, 500, "Não foi possível consultar a projeção.")
		return
	}
	reply(w, 200, map[string]string{"answer": answer})
}

func (a *App) telegramPlanning(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("MF_TELEGRAM_WEBHOOK_SECRET")
	chatID, err := strconv.ParseInt(os.Getenv("MF_TELEGRAM_CHAT_ID"), 10, 64)
	email := os.Getenv("MF_TELEGRAM_OWNER_EMAIL")
	if a.Demo || !a.Secure || len(secret) < 24 || err != nil || chatID <= 0 || email == "" ||
		subtle.ConstantTimeCompare([]byte(secret), []byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"))) != 1 {
		http.NotFound(w, r)
		return
	}
	var update struct {
		Message struct {
			Text string `json:"text"`
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
			From struct {
				ID int64 `json:"id"`
			} `json:"from"`
		} `json:"message"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&update) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	message := update.Message
	if message.Chat.Type != "private" || message.Chat.ID != chatID || message.From.ID != chatID {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var intent string
	switch strings.TrimSpace(message.Text) {
	case "/saldo":
		intent = "saldo"
	case "/compromissos":
		intent = "compromissos"
	case "/risco":
		intent = "risco"
	case "/metas":
		intent = "metas"
	default:
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var owner User
	if err := a.DB.QueryRowContext(r.Context(), "SELECT id,household_id FROM users WHERE email=?", email).Scan(&owner.ID, &owner.HouseholdID); err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	answer, err := a.planningAnswerFor(r.Context(), owner, intent)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	reply(w, 200, map[string]any{"method": "sendMessage", "chat_id": chatID, "text": answer, "protect_content": true})
}
