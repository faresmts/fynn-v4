package app

import (
	"database/sql"
	"meu-financeiro/internal/domain"
	"net/http"
	"strconv"
	"strings"
)

type Rule struct {
	ID          int64  `json:"id"`
	Description string `json:"description"`
	Amount      int64  `json:"amount_cents"`
	Day         int    `json:"day"`
	AccountID   int64  `json:"account_id"`
	CategoryID  int64  `json:"category_id"`
	StartsOn    string `json:"starts_on"`
	Type        string `json:"type"`
	Frequency   string `json:"frequency"`
	EndsOn      string `json:"ends_on"`
	Adjusted    int64  `json:"adjusted_cents"`
	AdjustFrom  string `json:"adjusted_from"`
	Shared      bool   `json:"shared"`
	OwnerID     int64  `json:"-"`
	AccountDate string `json:"-"`
}

func (r Rule) visibility() string {
	if r.Shared {
		return "household"
	}
	return "private"
}

// scheduledDate takes a validated competence month in YYYY-MM format.
func (r Rule) scheduledDate(month string) (string, bool) {
	if month < r.StartsOn || (r.Frequency == "annual" && month[5:] != r.StartsOn[5:]) {
		return "", false
	}
	date, err := domain.DueDate(month, r.Day)
	return date, err == nil && (r.EndsOn == "" || date <= r.EndsOn)
}

func (r Rule) amountAt(month string) int64 {
	if r.AdjustFrom != "" && month >= r.AdjustFrom {
		return r.Adjusted
	}
	return r.Amount
}

func (a *App) ruleList(u User) ([]Rule, error) {
	return activeRules(a.DB, u, false)
}

func activeRules(db rowQuerier, u User, includeShared bool) ([]Rule, error) {
	rows, e := db.Query(`SELECT r.id,r.description,r.amount_cents,r.day,r.account_id,r.category_id,
r.starts_on,r.type,r.frequency,r.ends_on,r.adjusted_cents,r.adjusted_from,r.shared,r.owner_id,a.opening_date FROM recurring_rules r
JOIN accounts a ON a.id=r.account_id AND a.archived=0
WHERE (r.owner_id=? OR (? AND r.shared=1)) AND r.household_id=? AND r.active=1 ORDER BY r.day,r.id`, u.ID, includeShared, u.HouseholdID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var x Rule
		if e = rows.Scan(&x.ID, &x.Description, &x.Amount, &x.Day, &x.AccountID, &x.CategoryID, &x.StartsOn, &x.Type, &x.Frequency, &x.EndsOn, &x.Adjusted, &x.AdjustFrom, &x.Shared, &x.OwnerID, &x.AccountDate); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (a *App) rules(w http.ResponseWriter, r *http.Request, u User) {
	out, e := a.ruleList(u)
	if e != nil {
		fail(w, 500, "Não foi possível carregar as recorrências.")
		return
	}
	reply(w, 200, out)
}
func (a *App) createRule(w http.ResponseWriter, r *http.Request, u User) {
	var x Rule
	if !decode(w, r, &x) {
		return
	}
	if x.Type == "" {
		x.Type = "expense"
	}
	if x.Frequency == "" {
		x.Frequency = "monthly"
	}
	if (x.Type != "expense" && x.Type != "income") || (x.Frequency != "monthly" && x.Frequency != "annual") {
		fail(w, 400, "Confira o tipo e a frequência da recorrência.")
		return
	}
	if x.Shared && x.Type != "expense" {
		fail(w, 400, "Somente despesas podem ser compartilhadas.")
		return
	}
	date, e := domain.DueDate(x.StartsOn, x.Day)
	if e != nil {
		fail(w, 400, "Confira o mês inicial e o dia da ocorrência.")
		return
	}
	if x.EndsOn != "" && (!domain.Date(x.EndsOn) || x.EndsOn < date) {
		fail(w, 400, "A data de término deve ser igual ou posterior à primeira ocorrência.")
		return
	}
	if x.AdjustFrom != "" || x.Adjusted != 0 {
		if !domain.Month(x.AdjustFrom) || x.AdjustFrom < x.StartsOn || !domain.ValidAmount(x.Adjusted) ||
			x.EndsOn != "" && x.AdjustFrom > x.EndsOn[:7] {
			fail(w, 400, "Informe o novo valor e o mês do reajuste dentro da vigência da regra.")
			return
		}
	}
	tx, e := a.DB.Begin()
	if e != nil {
		fail(w, 500, "Não foi possível salvar.")
		return
	}
	defer tx.Rollback()
	input := TransactionInput{Type: x.Type, Description: x.Description, Amount: x.Amount, AccountID: x.AccountID, CategoryID: &x.CategoryID, Date: date, Competence: x.StartsOn, DueDate: date, Status: "pending", Visibility: x.visibility()}
	if e = validateTransaction(tx, u, input); e != nil {
		fail(w, 400, e.Error())
		return
	}
	res, e := tx.Exec(`INSERT INTO recurring_rules(household_id,owner_id,account_id,category_id,description,amount_cents,day,starts_on,type,frequency,ends_on,adjusted_cents,adjusted_from,shared)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, u.HouseholdID, u.ID, x.AccountID, x.CategoryID, strings.TrimSpace(x.Description), x.Amount, x.Day, x.StartsOn, x.Type, x.Frequency, x.EndsOn, x.Adjusted, x.AdjustFrom, x.Shared)
	if e != nil {
		fail(w, 500, "Não foi possível salvar.")
		return
	}
	id, _ := res.LastInsertId()
	if e = tx.Commit(); e != nil {
		fail(w, 500, "Não foi possível salvar.")
		return
	}
	reply(w, 201, map[string]int64{"id": id})
}

func (a *App) shareRule(w http.ResponseWriter, r *http.Request, u User) {
	var input struct {
		Shared *bool `json:"shared"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Shared == nil {
		fail(w, 400, "Informe se a recorrência deve ser compartilhada.")
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, 500, "Não foi possível atualizar a recorrência.")
		return
	}
	defer tx.Rollback()
	rule := Rule{Shared: *input.Shared}
	err = tx.QueryRow(`UPDATE recurring_rules SET shared=?
WHERE id=? AND owner_id=? AND household_id=? AND type='expense' AND active=1 RETURNING id`,
		rule.Shared, r.PathValue("id"), u.ID, u.HouseholdID).Scan(&rule.ID)
	if err == sql.ErrNoRows {
		fail(w, 404, "Recorrência de despesa não encontrada.")
		return
	}
	if err == nil {
		_, err = tx.Exec(`UPDATE transactions SET visibility=?,version=version+1
WHERE recurring_rule_id=? AND owner_id=? AND household_id=? AND status='pending' AND visibility!=?`,
			rule.visibility(), rule.ID, u.ID, u.HouseholdID, rule.visibility())
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, 500, "Não foi possível atualizar a recorrência.")
		return
	}
	reply(w, 200, map[string]bool{"shared": rule.Shared})
}

func (a *App) deleteRule(w http.ResponseWriter, r *http.Request, u User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		fail(w, 404, "Recorrência não encontrada.")
		return
	}
	var deletedID int64
	err = a.DB.QueryRowContext(r.Context(), `UPDATE recurring_rules SET active=0
WHERE id=? AND owner_id=? AND household_id=? RETURNING id`, id, u.ID, u.HouseholdID).Scan(&deletedID)
	if err == sql.ErrNoRows {
		fail(w, 404, "Recorrência não encontrada.")
		return
	}
	if err != nil {
		fail(w, 500, "Não foi possível excluir a recorrência.")
		return
	}
	reply(w, 200, map[string]int64{"id": deletedID})
}

func (a *App) generateRules(w http.ResponseWriter, r *http.Request, u User) {
	var input struct {
		Month string `json:"month"`
	}
	if !decode(w, r, &input) {
		return
	}
	if !domain.Month(input.Month) {
		fail(w, 400, "Competência inválida.")
		return
	}
	tx, e := a.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, 500, "Não foi possível gerar as contas.")
		return
	}
	defer tx.Rollback()
	rules, e := activeRules(tx, u, false)
	if e != nil {
		fail(w, 500, "Não foi possível gerar as contas.")
		return
	}
	var count int64
	for _, x := range rules {
		date, scheduled := x.scheduledDate(input.Month)
		if !scheduled {
			continue
		}
		amount := x.amountAt(input.Month)
		res, err := tx.Exec(`INSERT INTO transactions(household_id,owner_id,type,description,amount_cents,expected_cents,account_id,category_id,date,competence,due_date,status,visibility,recurring_rule_id)
VALUES(?,?,?,?,?,?,?,?,?,?,?,'pending',?,?) ON CONFLICT(recurring_rule_id,competence) DO NOTHING`, u.HouseholdID, u.ID, x.Type, x.Description, amount, amount, x.AccountID, x.CategoryID, date, input.Month, date, x.visibility(), x.ID)
		if err != nil {
			fail(w, 500, "Não foi possível gerar as contas.")
			return
		}
		n, _ := res.RowsAffected()
		count += n
		if n > 0 {
			id, _ := res.LastInsertId()
			if _, e = tx.Exec("INSERT INTO audit(user_id,entity,entity_id,action) VALUES(?,'transaction',?,'recurring')", u.ID, id); e != nil {
				fail(w, 500, "Não foi possível gerar as contas.")
				return
			}
		}
	}
	if e = tx.Commit(); e != nil {
		fail(w, 500, "Não foi possível gerar as contas.")
		return
	}
	reply(w, 200, map[string]int64{"created": count})
}
