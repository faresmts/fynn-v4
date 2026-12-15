package app

import (
	"database/sql"
	"meu-financeiro/internal/domain"
	"net/http"
	"strings"
	"time"
)

type Card struct {
	ID          int64  `json:"id"`
	Institution string `json:"institution"`
	Name        string `json:"name"`
	Last4       string `json:"last4,omitempty"`
	Active      bool   `json:"active"`
	DueDay      int    `json:"due_day"`
	ClosingDay  int    `json:"closing_day"`
}

func (a *App) cards(w http.ResponseWriter, r *http.Request, u User) {
	rows, e := a.DB.Query(`SELECT id,institution,name,COALESCE(last4,''),active,due_day,closing_day FROM cards WHERE owner_id=? AND household_id=? ORDER BY active DESC,name`, u.ID, u.HouseholdID)
	if e != nil {
		fail(w, 500, "Não foi possível carregar os cartões.")
		return
	}
	defer rows.Close()
	out := []Card{}
	for rows.Next() {
		var c Card
		var active int
		if rows.Scan(&c.ID, &c.Institution, &c.Name, &c.Last4, &active, &c.DueDay, &c.ClosingDay) == nil {
			c.Active = active == 1
			out = append(out, c)
		}
	}
	reply(w, 200, out)
}

func cardDates(month string, due, closing int) (string, *string, error) {
	monthStart, err := time.Parse("2006-01", month)
	if err != nil {
		return "", nil, err
	}
	if due == 0 {
		due = 31
	}
	dueDate, err := domain.DueDate(month, due)
	if err != nil || closing == 0 {
		return dueDate, nil, err
	}
	if closing >= due {
		monthStart = monthStart.AddDate(0, -1, 0)
	}
	closingDate, err := domain.DueDate(monthStart.Format("2006-01"), closing)
	return dueDate, &closingDate, err
}

func (a *App) scheduleCard(w http.ResponseWriter, r *http.Request, u User) {
	var in struct {
		Due     int `json:"due_day"`
		Closing int `json:"closing_day"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Due < 1 || in.Due > 31 || in.Closing < 1 || in.Closing > 31 || in.Closing == in.Due {
		fail(w, 400, "Informe dias diferentes para vencimento e fechamento.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível editar o cartão.")
		return
	}
	defer tx.Rollback()
	var card int64
	err = tx.QueryRow("UPDATE cards SET due_day=?,closing_day=? WHERE id=? AND owner_id=? AND household_id=? RETURNING id",
		in.Due, in.Closing, r.PathValue("id"), u.ID, u.HouseholdID).Scan(&card)
	if err == sql.ErrNoRows {
		fail(w, 404, "Cartão não encontrado.")
		return
	}
	if err == nil {
		err = updateInvoiceDates(tx, card, in.Due, in.Closing)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Não foi possível editar o calendário do cartão.")
		return
	}
	reply(w, 200, map[string]int64{"id": card})
}

func updateInvoiceDates(tx *sql.Tx, card int64, due, closing int) error {
	rows, err := tx.Query("SELECT reference_month FROM card_invoices WHERE card_id=? AND status='open'", card)
	if err != nil {
		return err
	}
	defer rows.Close()
	months := []string{}
	for rows.Next() {
		var month string
		if err = rows.Scan(&month); err != nil {
			return err
		}
		months = append(months, month)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, month := range months {
		dueDate, closingDate, err := cardDates(month, due, closing)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE card_invoices SET due_date=?,closing_date=? WHERE card_id=? AND reference_month=?", dueDate, closingDate, card, month); err != nil {
			return err
		}
	}
	return nil
}
func (a *App) createCard(w http.ResponseWriter, r *http.Request, u User) {
	var in struct {
		Institution string `json:"institution"`
		Name        string `json:"name"`
		Last4       string `json:"last4"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Institution = strings.ToLower(strings.TrimSpace(in.Institution))
	in.Name = strings.TrimSpace(in.Name)
	in.Last4 = strings.TrimSpace(in.Last4)
	if in.Institution != "picpay" && in.Institution != "nubank" && in.Institution != "mercado_pago" {
		fail(w, 400, "Instituição de cartão inválida.")
		return
	}
	if !textValid(in.Name, 80) || len(in.Last4) > 4 {
		fail(w, 400, "Informe o nome e os 4 últimos dígitos do cartão.")
		return
	}
	res, e := a.DB.Exec(`INSERT INTO cards(household_id,owner_id,institution,name,last4) VALUES(?,?,?,?,?)`, u.HouseholdID, u.ID, in.Institution, in.Name, in.Last4)
	if e != nil {
		fail(w, 409, "Esse cartão já está cadastrado.")
		return
	}
	id, _ := res.LastInsertId()
	reply(w, 201, Card{ID: id, Institution: in.Institution, Name: in.Name, Last4: in.Last4, Active: true})
}
