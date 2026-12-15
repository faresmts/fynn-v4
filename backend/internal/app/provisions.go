package app

import (
	"database/sql"
	"errors"
	"meu-financeiro/internal/domain"
	"net/http"
	"strings"
	"time"
)

type provision struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Target        int64  `json:"target_cents"`
	Reserved      int64  `json:"reserved_cents"`
	Due           string `json:"due_date"`
	TransactionID int64  `json:"transaction_id,omitempty"`
	Monthly       int64  `json:"monthly_cents"`
}

func readProvisions(db rowQuerier, u User, asOf time.Time) ([]provision, error) {
	rows, err := db.Query(`SELECT p.id,p.name,p.target_cents,p.reserved_cents,p.due_date,coalesce(p.transaction_id,0)
FROM planning_provisions p LEFT JOIN transactions t ON t.id=p.transaction_id
WHERE p.owner_id=? AND coalesce(t.status,'pending')!='paid' ORDER BY p.due_date,p.id`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []provision{}
	for rows.Next() {
		var p provision
		if err := rows.Scan(&p.ID, &p.Name, &p.Target, &p.Reserved, &p.Due, &p.TransactionID); err != nil {
			return nil, err
		}
		due, err := time.Parse(planningDate, p.Due)
		if err != nil {
			return nil, err
		}
		months := int64(max(1, (due.Year()-asOf.Year())*12+int(due.Month())-int(asOf.Month())+1))
		p.Monthly = (p.Target - p.Reserved + months - 1) / months
		out = append(out, p)
	}
	return out, rows.Err()
}

func (a *App) saveProvision(w http.ResponseWriter, r *http.Request, u User) {
	var p provision
	if !decode(w, r, &p) {
		return
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.ID < 0 || !textValid(p.Name, 100) || !domain.ValidAmount(p.Target) || p.Reserved < 0 || p.Reserved > p.Target || !domain.Date(p.Due) || p.TransactionID < 0 {
		fail(w, 400, "Confira nome, valor, reserva e vencimento.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível salvar a provisão.")
		return
	}
	defer tx.Rollback()
	if p.TransactionID > 0 {
		var due string
		err = tx.QueryRow(`SELECT due_date FROM transactions WHERE id=? AND owner_id=? AND household_id=? AND type='expense' AND status='pending'
AND NOT EXISTS(SELECT 1 FROM card_installments WHERE transaction_id=transactions.id)`, p.TransactionID, u.ID, u.HouseholdID).Scan(&due)
		if errors.Is(err, sql.ErrNoRows) || err == nil && p.Due != due {
			fail(w, 400, "Escolha uma despesa pendente sua com o mesmo vencimento.")
			return
		}
	}
	if err == nil && p.ID == 0 {
		err = tx.QueryRow(`INSERT INTO planning_provisions(owner_id,name,target_cents,reserved_cents,due_date,transaction_id)
VALUES(?,?,?,?,?,nullif(?,0)) RETURNING id`, u.ID, p.Name, p.Target, p.Reserved, p.Due, p.TransactionID).Scan(&p.ID)
	} else if err == nil {
		err = tx.QueryRow(`UPDATE planning_provisions SET name=?,target_cents=?,reserved_cents=?,due_date=?,transaction_id=nullif(?,0)
WHERE id=? AND owner_id=? RETURNING id`, p.Name, p.Target, p.Reserved, p.Due, p.TransactionID, p.ID, u.ID).Scan(&p.ID)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 404, "Provisão não encontrada.")
			return
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 409, "Não foi possível salvar a provisão. Confira se o lançamento já está vinculado.")
		return
	}
	reply(w, 200, p)
}
