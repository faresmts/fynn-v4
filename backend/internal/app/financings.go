package app

import (
	"database/sql"
	"meu-financeiro/internal/domain"
	"net/http"
	"strings"
	"time"
)

type financing struct {
	Payments     []financingPayment `json:"payments"`
	ID           int64              `json:"id"`
	Name         string             `json:"name"`
	Total        int64              `json:"total_cents"`
	Paid         int64              `json:"paid_cents"`
	Installments int                `json:"installments"`
	Installment  int64              `json:"installment_cents"`
	FirstDue     string             `json:"first_due_date"`
	AccountID    int64              `json:"account_id"`
}
type financingPayment struct {
	ID     int64  `json:"id"`
	Date   string `json:"paid_on"`
	Amount int64  `json:"amount_cents"`
}

func (a *App) financings(w http.ResponseWriter, r *http.Request, u User) {
	rows, err := a.DB.Query(`SELECT f.id,f.name,f.total_cents,f.paid_cents,f.installments,f.installment_cents,f.first_due_date,coalesce(f.account_id,0),
	coalesce(p.id,0),coalesce(p.paid_on,''),coalesce(p.amount_cents,0) FROM financings f
	LEFT JOIN financing_payments p ON p.financing_id=f.id WHERE f.owner_id=? ORDER BY f.id DESC,p.paid_on DESC,p.id DESC`, u.ID)
	if err != nil {
		fail(w, 500, "Falha ao carregar financiamentos.")
		return
	}
	defer rows.Close()
	items := []financing{}
	for rows.Next() {
		var f financing
		var payment financingPayment
		if err = rows.Scan(&f.ID, &f.Name, &f.Total, &f.Paid, &f.Installments, &f.Installment, &f.FirstDue, &f.AccountID, &payment.ID, &payment.Date, &payment.Amount); err != nil {
			fail(w, 500, "Erro de leitura.")
			return
		}
		if len(items) == 0 || items[len(items)-1].ID != f.ID {
			f.Payments = []financingPayment{}
			items = append(items, f)
		}
		if payment.ID != 0 {
			contract := &items[len(items)-1]
			contract.Payments = append(contract.Payments, payment)
		}
	}
	if rows.Err() != nil {
		fail(w, 500, "Erro de leitura.")
		return
	}
	reply(w, 200, items)
}
func (a *App) createFinancing(w http.ResponseWriter, r *http.Request, u User) {
	var f financing
	if !decode(w, r, &f) {
		return
	}
	f.Name = strings.TrimSpace(f.Name)
	if !textValid(f.Name, 100) || !domain.ValidAmount(f.Total) || f.Paid < 0 || f.Paid > f.Total || f.Installments < 1 || !domain.ValidAmount(f.Installment) {
		fail(w, 400, "Confira os valores e a quantidade de parcelas.")
		return
	}
	result, err := a.DB.Exec("INSERT INTO financings(owner_id,name,total_cents,paid_cents,installments,installment_cents) VALUES(?,?,?,?,?,?)", u.ID, f.Name, f.Total, f.Paid, f.Installments, f.Installment)
	if err != nil {
		fail(w, 500, "Falha ao cadastrar financiamento.")
		return
	}
	f.ID, _ = result.LastInsertId()
	f.Payments = []financingPayment{}
	reply(w, 201, f)
}
func (a *App) payFinancing(w http.ResponseWriter, r *http.Request, u User) {
	var input struct {
		Paid *int64 `json:"paid_cents"`
		Date string `json:"paid_on"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Paid == nil {
		fail(w, 400, "Informe o valor já pago.")
		return
	}
	var paid int64
	if input.Date == "" {
		input.Date = today()
	}
	if !domain.Date(input.Date) || input.Date > today() {
		fail(w, 400, "Informe uma data de pagamento até hoje.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Falha ao iniciar pagamento.")
		return
	}
	defer tx.Rollback()
	var accountID int64
	var name string
	err = tx.QueryRow("SELECT coalesce(account_id,0), name FROM financings WHERE id=? AND owner_id=?", r.PathValue("id"), u.ID).Scan(&accountID, &name)
	if err != nil {
		fail(w, 404, "Financiamento indisponível.")
		return
	}
	var categoryID int64
	if accountID != 0 {
		_, err = tx.Exec(`INSERT INTO categories(household_id,name,type) VALUES(?,'Financiamentos','expense') ON CONFLICT DO NOTHING`, u.HouseholdID)
		if err == nil {
			err = tx.QueryRow("SELECT id FROM categories WHERE household_id=? AND name='Financiamentos' AND type='expense'", u.HouseholdID).Scan(&categoryID)
		}
		if err != nil {
			fail(w, 500, "Não foi possível preparar o pagamento.")
			return
		}
	}
	err = tx.QueryRow(`UPDATE financings SET paid_cents=MIN(total_cents,paid_cents+installment_cents)
 WHERE id=? AND owner_id=? AND paid_cents=? AND paid_cents<total_cents RETURNING paid_cents`, r.PathValue("id"), u.ID, *input.Paid).Scan(&paid)
	if err == sql.ErrNoRows {
		fail(w, 409, "O financiamento está quitado, indisponível ou mudou. Confira os valores atualizados.")
		return
	}
	if err != nil {
		fail(w, 500, "Falha ao registrar pagamento.")
		return
	}
	var transactionID int64
	if accountID != 0 {
		entry := TransactionInput{Type: "expense", Description: name, AccountID: accountID, CategoryID: &categoryID,
			Amount: paid - *input.Paid, Date: input.Date, Competence: input.Date[:7], DueDate: input.Date, Status: "paid", PaidDate: &input.Date, Visibility: "private"}
		if err = validateTransaction(tx, u, entry); err != nil {
			fail(w, 400, err.Error())
			return
		}
		transactionID, err = insertTransaction(tx, u, entry)
	}
	if err == nil {
		_, err = tx.Exec("INSERT INTO financing_payments(financing_id,paid_on,amount_cents,transaction_id) VALUES(?,?,?,nullif(?,0))", r.PathValue("id"), input.Date, paid-*input.Paid, transactionID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Falha ao gravar o histórico.")
		return
	}
	reply(w, 200, map[string]int64{"paid_cents": paid})
}
func (a *App) deleteFinancingPayment(w http.ResponseWriter, r *http.Request, u User) {
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Falha ao iniciar exclusão.")
		return
	}
	defer tx.Rollback()
	var amount int64
	var transactionID int64
	err = tx.QueryRow(`DELETE FROM financing_payments WHERE id=? AND financing_id=?
	AND financing_id IN (SELECT id FROM financings WHERE owner_id=?) RETURNING amount_cents,coalesce(transaction_id,0)`, r.PathValue("payment"), r.PathValue("id"), u.ID).Scan(&amount, &transactionID)
	if err == sql.ErrNoRows {
		fail(w, 404, "Pagamento não encontrado.")
		return
	}
	if err == nil {
		_, err = tx.Exec("UPDATE financings SET paid_cents=paid_cents-? WHERE id=? AND owner_id=?", amount, r.PathValue("id"), u.ID)
	}
	if err == nil && transactionID != 0 {
		_, err = tx.Exec("UPDATE transactions SET status='cancelled',version=version+1 WHERE id=?", transactionID)
		if err == nil {
			_, err = tx.Exec("INSERT INTO audit(user_id,entity,entity_id,action) VALUES(?,'transaction',?,'cancel')", u.ID, transactionID)
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Falha ao excluir o pagamento.")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func (a *App) scheduleFinancing(w http.ResponseWriter, r *http.Request, u User) {
	var in struct {
		FirstDue  string `json:"first_due_date"`
		AccountID int64  `json:"account_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !domain.Date(in.FirstDue) || in.AccountID < 1 {
		fail(w, 400, "Informe o primeiro vencimento do contrato e a conta.")
		return
	}
	var id int64
	err := a.DB.QueryRow(`UPDATE financings SET first_due_date=?,account_id=?
WHERE id=? AND owner_id=? AND EXISTS(SELECT 1 FROM accounts WHERE id=? AND owner_id=? AND household_id=? AND archived=0)
RETURNING id`, in.FirstDue, in.AccountID, r.PathValue("id"), u.ID, in.AccountID, u.ID, u.HouseholdID).Scan(&id)
	if err != nil {
		fail(w, 400, "Confira o financiamento e a conta.")
		return
	}
	reply(w, 200, map[string]int64{"id": id})
}

func projectFinancing(tx *sql.Tx, u User, end time.Time) ([]plannedEvent, []string, error) {
	rows, err := tx.Query(`SELECT f.id,f.name,f.total_cents-f.paid_cents,f.paid_cents,f.installment_cents,
CASE WHEN a.archived=0 THEN f.first_due_date ELSE '' END
FROM financings f LEFT JOIN accounts a ON a.id=f.account_id WHERE f.owner_id=? AND f.total_cents>f.paid_cents ORDER BY f.id`, u.ID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	events := []plannedEvent{}
	unscheduled := []string{}
	for rows.Next() {
		var id, remaining, paid, amount int64
		var name, first string
		if err := rows.Scan(&id, &name, &remaining, &paid, &amount, &first); err != nil {
			return nil, nil, err
		}
		if first == "" {
			unscheduled = append(unscheduled, name)
			continue
		}
		date, err := time.Parse(planningDate, first)
		if err != nil {
			return nil, nil, err
		}
		period := date.AddDate(0, 0, 1-date.Day())
		skipped := paid / amount
		months := int64((end.Year()-period.Year())*12 + int(end.Month()) - int(period.Month()))
		for installment := skipped; installment <= months && remaining > 0; installment++ {
			due, err := domain.DueDate(period.AddDate(0, int(installment), 0).Format("2006-01"), date.Day())
			if err != nil {
				return nil, nil, err
			}
			part := min(remaining, amount)
			if installment == skipped {
				part = min(remaining, amount-paid%amount)
			}
			events = append(events, plannedEvent{Source: "financing", ID: id, Kind: "expense", Description: name, Due: due, Amount: part})
			remaining -= part
		}
	}
	return events, unscheduled, rows.Err()
}
