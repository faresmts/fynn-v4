package app

import (
	"database/sql"
	"errors"
	"meu-financeiro/internal/domain"
	"net/http"
	"strconv"
	"strings"
)

type savingsBalance struct {
	Month  string `json:"month"`
	Amount int64  `json:"amount_cents"`
}

type savingsJar struct {
	ID      int64            `json:"id"`
	Name    string           `json:"name"`
	Kind    string           `json:"kind"`
	Balance int64            `json:"balance_cents"`
	History []savingsBalance `json:"history"`
}

func (a *App) savings(w http.ResponseWriter, r *http.Request, u User) {
	tx, err := a.DB.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		fail(w, 500, "Não foi possível carregar os cofrinhos.")
		return
	}
	defer tx.Rollback()
	jars, err := readSavings(tx, u)
	if err != nil {
		fail(w, 500, "Não foi possível carregar os cofrinhos.")
		return
	}
	reply(w, 200, jars)
}

func readSavings(tx *sql.Tx, u User) ([]savingsJar, error) {
	rows, err := tx.Query(`SELECT j.id,j.name,j.kind,coalesce(sum(t.amount_cents),0)
FROM savings_jars j LEFT JOIN transactions t ON t.destination_id=j.account_id AND t.status='paid'
WHERE j.owner_id=? GROUP BY j.id ORDER BY j.id`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jars := []savingsJar{}
	for rows.Next() {
		j := savingsJar{History: []savingsBalance{}}
		if err := rows.Scan(&j.ID, &j.Name, &j.Kind, &j.Balance); err != nil {
			return nil, err
		}
		jars = append(jars, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range jars {
		jar := &jars[i]
		if jar.Kind != "manual" {
			continue
		}
		rows, err := tx.Query("SELECT month,amount_cents FROM savings_snapshots WHERE jar_id=? ORDER BY month DESC", jar.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var s savingsBalance
			if err := rows.Scan(&s.Month, &s.Amount); err != nil {
				rows.Close()
				return nil, err
			}
			jar.History = append(jar.History, s)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if len(jar.History) > 0 {
			jar.Balance = jar.History[0].Amount
		}
	}
	return jars, nil
}

func (a *App) createSavings(w http.ResponseWriter, r *http.Request, u User) {
	var x struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if !decode(w, r, &x) {
		return
	}
	if !textValid(x.Name, 100) || (x.Kind != "jar" && x.Kind != "investment" && x.Kind != "manual") {
		fail(w, 400, "Confira o nome e o tipo do cofrinho.")
		return
	}
	name := strings.TrimSpace(x.Name)
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível criar o cofrinho.")
		return
	}
	defer tx.Rollback()
	var account sql.NullInt64
	if x.Kind != "manual" {
		err = tx.QueryRow(`INSERT INTO accounts(household_id,owner_id,name,kind,opening_cents,opening_date,archived)
 VALUES(?,?,?,'savings',0,?,1) RETURNING id`, u.HouseholdID, u.ID, name, today()).Scan(&account)
	}
	if err == nil {
		_, err = tx.Exec("INSERT INTO savings_jars(owner_id,name,kind,account_id) VALUES(?,?,?,?)", u.ID, name, x.Kind, account)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Não foi possível criar o cofrinho.")
		return
	}
	reply(w, 201, map[string]bool{"ok": true})
}

func (a *App) saveSavingsBalance(w http.ResponseWriter, r *http.Request, u User) {
	var x savingsBalance
	if !decode(w, r, &x) {
		return
	}
	if !domain.Month(x.Month) || x.Month > today()[:7] || x.Amount < 0 || x.Amount > domain.MaxCents {
		fail(w, 400, "Confira o mês e o saldo informado.")
		return
	}
	var id int64
	err := a.DB.QueryRow(`INSERT INTO savings_snapshots(jar_id,month,amount_cents)
 SELECT id,?,? FROM savings_jars WHERE id=? AND owner_id=? AND kind='manual'
 ON CONFLICT(jar_id,month) DO UPDATE SET amount_cents=excluded.amount_cents RETURNING jar_id`,
		x.Month, x.Amount, r.PathValue("id"), u.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Cofrinho manual não encontrado.")
		return
	}
	if err != nil {
		fail(w, 500, "Não foi possível salvar o saldo.")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func (a *App) savingsDeposit(w http.ResponseWriter, r *http.Request, u User) {
	var x struct {
		Account int64  `json:"account_id"`
		Amount  int64  `json:"amount_cents"`
		Key     string `json:"request_key"`
	}
	if !decode(w, r, &x) {
		return
	}
	if !domain.ValidAmount(x.Amount) || x.Account <= 0 || len(x.Key) < 16 || len(x.Key) > 100 {
		fail(w, 400, "Confira a conta e o valor do aporte.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível registrar o aporte.")
		return
	}
	defer tx.Rollback()
	var dest int64
	var name string
	err = tx.QueryRow("SELECT account_id,name FROM savings_jars WHERE id=? AND owner_id=? AND kind!='manual'", r.PathValue("id"), u.ID).Scan(&dest, &name)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Destino do aporte não encontrado.")
		return
	}
	if err != nil {
		fail(w, 500, "Não foi possível registrar o aporte.")
		return
	}
	fingerprint := r.PathValue("id") + ":" + strconv.FormatInt(x.Account, 10) + ":" + strconv.FormatInt(x.Amount, 10)
	var previous string
	err = tx.QueryRow("SELECT fingerprint FROM idempotency WHERE user_id=? AND key=?", u.ID, x.Key).Scan(&previous)
	if err == nil {
		if previous != fingerprint {
			fail(w, 409, "Este aporte já foi registrado com outros dados.")
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		fail(w, 500, "Não foi possível registrar o aporte.")
		return
	}
	date := today()
	var balance int64
	err = tx.QueryRow(`SELECT a.opening_cents+coalesce((SELECT sum(CASE WHEN t.account_id=a.id AND t.type!='income' THEN -t.amount_cents ELSE t.amount_cents END)
 FROM transactions t WHERE (t.account_id=a.id OR t.destination_id=a.id) AND t.status='paid' AND t.paid_date<=?),0)
 FROM accounts a WHERE a.id=? AND a.owner_id=? AND a.household_id=? AND a.archived=0 AND a.opening_date<=?`,
		date, x.Account, u.ID, u.HouseholdID, date).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && balance < x.Amount) {
		fail(w, 400, "Escolha uma conta com saldo suficiente para o aporte.")
		return
	}
	if err != nil {
		fail(w, 500, "Não foi possível conferir o saldo.")
		return
	}
	id, err := insertTransaction(tx, u, TransactionInput{Type: "transfer", Description: "Aporte · " + name, AccountID: x.Account, DestinationID: &dest,
		Amount: x.Amount, Date: date, Competence: date[:7], DueDate: date, PaidDate: &date, Status: "paid", Visibility: "private"})
	if err == nil {
		_, err = tx.Exec("INSERT INTO idempotency(user_id,key,fingerprint,transaction_id) VALUES(?,?,?,?)", u.ID, x.Key, fingerprint, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Não foi possível registrar o aporte.")
		return
	}
	reply(w, 201, map[string]bool{"ok": true})
}
