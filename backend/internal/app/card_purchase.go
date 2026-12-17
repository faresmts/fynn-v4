package app

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"meu-financeiro/internal/domain"
	"net/http"
	"strings"
	"time"
)

func purchaseStatementMonth(date time.Time, due, closing int) (time.Time, error) {
	month := date.AddDate(0, 0, 1-date.Day())
	for {
		_, closeDate, err := cardDates(month.Format("2006-01"), due, closing)
		if err != nil {
			return time.Time{}, err
		}
		if *closeDate > date.Format(planningDate) {
			return month, nil
		}
		month = month.AddDate(0, 1, 0)
	}
}

func (a *App) createCardPurchase(w http.ResponseWriter, r *http.Request, u User) {
	var in struct {
		Date         string `json:"date"`
		Description  string `json:"description"`
		Total        int64  `json:"total_cents"`
		Installments int    `json:"installments"`
		CategoryID   int64  `json:"category_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	in.Description = strings.TrimSpace(in.Description)
	if len(key) < 16 || len(key) > 96 || !domain.Date(in.Date) || in.Date > today() || !textValid(in.Description, 180) ||
		!domain.ValidAmount(in.Total) || in.Installments < 1 || in.Installments > 60 || in.Total < int64(in.Installments) || in.CategoryID < 0 {
		fail(w, 400, "Confira a descrição, a data, o valor e as parcelas.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível iniciar a compra.")
		return
	}
	defer tx.Rollback()
	var card int64
	var due, closing int
	err = tx.QueryRow(`SELECT id,due_day,closing_day FROM cards WHERE id=? AND owner_id=? AND household_id=? AND active=1`,
		r.PathValue("id"), u.ID, u.HouseholdID).Scan(&card, &due, &closing)
	if err != nil || due == 0 || closing == 0 {
		fail(w, 400, "Configure o fechamento e o vencimento do cartão.")
		return
	}
	data, _ := json.Marshal(in)
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(data))
	var saved string
	err = tx.QueryRow("SELECT fingerprint FROM card_purchase_requests WHERE card_id=? AND request_key=?", card, key).Scan(&saved)
	if err == nil {
		if saved != fingerprint {
			fail(w, 409, "Esta chave já está ligada a outra compra.")
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
		return
	}
	if err != sql.ErrNoRows {
		fail(w, 500, "Não foi possível conferir a compra.")
		return
	}
	if in.CategoryID > 0 {
		var valid bool
		err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM categories WHERE id=? AND household_id=? AND type='expense')",
			in.CategoryID, u.HouseholdID).Scan(&valid)
		if err != nil || !valid {
			fail(w, 400, "Categoria inválida.")
			return
		}
	}
	date, _ := time.Parse(planningDate, in.Date)
	month, err := purchaseStatementMonth(date, due, closing)
	if err != nil {
		fail(w, 400, "Não foi possível calcular a primeira fatura.")
		return
	}
	for i := range in.Installments {
		period := month.AddDate(0, i, 0).Format("2006-01")
		invoice, err := openInvoice(tx, card, period)
		if err != nil {
			fail(w, 409, "Uma das faturas está fechada ou indisponível.")
			return
		}
		share := in.Total / int64(in.Installments)
		if int64(i) < in.Total%int64(in.Installments) {
			share++
		}
		if _, err = tx.Exec(`INSERT INTO card_installments(invoice_id,description,purchase_date,installment_no,installment_total,amount_cents,category_id,series_key)
VALUES (?,?,?,?,?,?,nullif(?,0),?)`, invoice, in.Description, in.Date, i+1, in.Installments, share, in.CategoryID, key); err != nil {
			fail(w, 409, "Não foi possível gravar as parcelas. Confira se a compra já foi cadastrada.")
			return
		}
		if _, err = tx.Exec("UPDATE card_invoices SET total_cents=total_cents+? WHERE id=?", share, invoice); err != nil {
			fail(w, 500, "Não foi possível atualizar o valor da fatura.")
			return
		}
	}
	_, err = tx.Exec("INSERT INTO card_purchase_requests(card_id,request_key,fingerprint) VALUES(?,?,?)", card, key, fingerprint)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Não foi possível concluir o cadastro da compra.")
		return
	}
	reply(w, 201, map[string]bool{"ok": true})
}
