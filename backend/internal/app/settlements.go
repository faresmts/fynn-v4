package app

import (
	"database/sql"
	"errors"
	"meu-financeiro/internal/domain"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
	"net/http"
	"strconv"
)

type Settlement struct {
	ID          int64  `json:"id"`
	SenderID    int64  `json:"sender_id"`
	Sender      string `json:"sender"`
	ReceiverID  int64  `json:"receiver_id"`
	Receiver    string `json:"receiver"`
	AmountCents int64  `json:"amount_cents"`
	Month       string `json:"month"`
	SettledOn   string `json:"settled_on"`
	Note        string `json:"note"`
}

func (a *App) settlements(w http.ResponseWriter, r *http.Request, u User) {
	month := r.URL.Query().Get("month")
	if month == "" {
		month = today()[:7]
	}
	if !domain.Month(month) {
		fail(w, 400, "Competência inválida.")
		return
	}
	rows, e := a.DB.Query(`SELECT s.id,s.sender_id,su.name,s.receiver_id,ru.name,s.amount_cents,s.month,s.settled_on,s.note FROM settlements s JOIN users su ON su.id=s.sender_id JOIN users ru ON ru.id=s.receiver_id WHERE s.household_id=? AND s.month=? ORDER BY s.settled_on DESC,s.id DESC`, u.HouseholdID, month)
	if e != nil {
		fail(w, 500, "Não foi possível carregar os acertos.")
		return
	}
	defer rows.Close()
	out := []Settlement{}
	for rows.Next() {
		var x Settlement
		if e = rows.Scan(&x.ID, &x.SenderID, &x.Sender, &x.ReceiverID, &x.Receiver, &x.AmountCents, &x.Month, &x.SettledOn, &x.Note); e != nil {
			fail(w, 500, "Falha na leitura dos acertos.")
			return
		}
		out = append(out, x)
	}
	reply(w, 200, out)
}
func (a *App) settlementAccounts(w http.ResponseWriter, r *http.Request, u User) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id,name FROM accounts
 WHERE owner_id=? AND household_id=? AND archived=0 ORDER BY name,id`, r.PathValue("id"), u.HouseholdID)
	if err != nil {
		fail(w, 500, "Não foi possível carregar as contas de recebimento.")
		return
	}
	defer rows.Close()
	type option struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	options := []option{}
	for rows.Next() {
		var account option
		if err = rows.Scan(&account.ID, &account.Name); err != nil {
			fail(w, 500, "Não foi possível carregar as contas de recebimento.")
			return
		}
		options = append(options, account)
	}
	if err = rows.Err(); err != nil {
		fail(w, 500, "Não foi possível carregar as contas de recebimento.")
		return
	}
	reply(w, 200, options)
}

func (a *App) createSettlement(w http.ResponseWriter, r *http.Request, u User) {
	var x struct {
		SenderID    int64  `json:"sender_id"`
		ReceiverID  int64  `json:"receiver_id"`
		AccountID   int64  `json:"receiver_account_id"`
		AmountCents int64  `json:"amount_cents"`
		Month       string `json:"month"`
		SettledOn   string `json:"settled_on"`
		Note        string `json:"note"`
	}
	if !decode(w, r, &x) {
		return
	}
	if x.SenderID == x.ReceiverID || !domain.ValidAmount(x.AmountCents) || !domain.Month(x.Month) || !domain.Date(x.SettledOn) || x.SettledOn > today() || len(x.Note) > 200 {
		fail(w, 400, "Confira as pessoas, valor, competência e data do acerto.")
		return
	}
	if u.ID != x.SenderID && u.ID != x.ReceiverID {
		fail(w, 403, "Apenas os participantes podem registrar o acerto.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível registrar o acerto.")
		return
	}
	defer tx.Rollback()

	var sender string
	var opening string
	err = tx.QueryRow(`SELECT sender.name,a.opening_date FROM accounts a JOIN users sender ON sender.id=?
 WHERE sender.household_id=a.household_id AND a.id=? AND a.owner_id=? AND a.household_id=? AND a.archived=0`,
		x.SenderID, x.AccountID, x.ReceiverID, u.HouseholdID).Scan(&sender, &opening)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && x.SettledOn < opening) {
		fail(w, 400, "Selecione uma conta de quem recebe, aberta na data do Pix.")
		return
	}
	var id int64
	if err == nil {
		err = tx.QueryRow(`INSERT INTO settlements(household_id,sender_id,receiver_id,amount_cents,month,settled_on,note,created_by)
 VALUES(?,?,?,?,?,?,?,?) RETURNING id`, u.HouseholdID, x.SenderID, x.ReceiverID, x.AmountCents, x.Month, x.SettledOn, x.Note, u.ID).Scan(&id)
		var conflict *sqlite.Error
		if errors.As(err, &conflict) && conflict.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			fail(w, 409, "Esse acerto já foi registrado.")
			return
		}
	}
	var category int64
	if err == nil {
		_, err = tx.Exec("INSERT INTO categories(household_id,name,type) VALUES(?,'Reembolso','income') ON CONFLICT(household_id,name,type) DO NOTHING", u.HouseholdID)
	}
	if err == nil {
		err = tx.QueryRow("SELECT id FROM categories WHERE household_id=? AND name='Reembolso' AND type='income'", u.HouseholdID).Scan(&category)
	}
	var receipt int64
	if err == nil {
		receipt, err = insertTransaction(tx, User{ID: x.ReceiverID, HouseholdID: u.HouseholdID}, TransactionInput{
			Type: "income", Description: "Acerto da casa · " + sender, Amount: x.AmountCents, AccountID: x.AccountID,
			CategoryID: &category, Date: x.SettledOn, Competence: x.SettledOn[:7], DueDate: x.SettledOn,
			Status: "paid", PaidDate: &x.SettledOn, Visibility: "private",
		})
	}
	if err == nil {
		_, err = tx.Exec("UPDATE settlements SET receipt_transaction_id=? WHERE id=?", receipt, id)
	}
	if err == nil {
		_, err = tx.Exec("INSERT INTO audit(user_id,entity,entity_id,action) VALUES(?,'settlement',?,'create')", u.ID, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Não foi possível registrar o acerto.")
		return
	}
	reply(w, 201, map[string]int64{"id": id})
}

func (a *App) deleteSettlement(w http.ResponseWriter, r *http.Request, u User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, 404, "Acerto não encontrado.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível excluir o acerto.")
		return
	}
	defer tx.Rollback()
	var receipt sql.NullInt64
	err = tx.QueryRow("DELETE FROM settlements WHERE id=? AND household_id=? RETURNING receipt_transaction_id", id, u.HouseholdID).Scan(&receipt)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Acerto não encontrado.")
		return
	}
	if err == nil && receipt.Valid {
		_, err = tx.Exec("DELETE FROM transactions WHERE id=?", receipt.Int64)
	}
	if err == nil {
		_, err = tx.Exec("INSERT INTO audit(user_id,entity,entity_id,action) VALUES(?,'settlement',?,'delete')", u.ID, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Não foi possível excluir o acerto.")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}
