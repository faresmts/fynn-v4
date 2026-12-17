package app

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
)

func (a *App) deleteFinancialSource(card bool) func(http.ResponseWriter, *http.Request, User) {
	return func(w http.ResponseWriter, r *http.Request, u User) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			fail(w, 404, "Conta ou cartão não encontrado.")
			return
		}
		err = a.deleteSource(r, u, id, card)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 404, "Conta ou cartão não encontrado.")
			return
		}
		if err != nil {
			log.Printf("Excluir conta ou cartão: %v", err)
			fail(w, 500, "Não foi possível excluir. Nenhuma alteração foi salva.")
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	}
}

func (a *App) deleteSource(r *http.Request, u User, id int64, card bool) error {
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	entity := "account"
	var clearing sql.NullInt64
	var owned int64
	transactionIDs := `SELECT id FROM transactions WHERE account_id=?1 OR destination_id=?1
		OR recurring_rule_id IN (SELECT id FROM recurring_rules WHERE account_id=?1)`
	if card {
		entity = "card"
		err = tx.QueryRow("SELECT id,clearing_account_id FROM cards WHERE id=? AND owner_id=? AND household_id=?", id, u.ID, u.HouseholdID).Scan(&owned, &clearing)
		transactionIDs = `SELECT id FROM transactions WHERE card_id=?1
			OR id IN (SELECT payment_transaction_id FROM card_invoices WHERE card_id=?1)
			OR id IN (SELECT l.transaction_id FROM card_installments l JOIN card_invoices i ON i.id=l.invoice_id WHERE i.card_id=?1)`
	} else {
		err = tx.QueryRow("SELECT id FROM accounts WHERE id=? AND owner_id=? AND household_id=? AND archived=0", id, u.ID, u.HouseholdID).Scan(&owned)
	}
	if err != nil {
		return err
	}

	// Keep the affected IDs available until all references have been handled.
	if _, err = tx.Exec("CREATE TEMP TABLE deletion_transactions(id INTEGER PRIMARY KEY)"); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO deletion_transactions "+transactionIDs, id); err != nil {
		return err
	}
	for _, query := range []string{
		"DELETE FROM transaction_shares WHERE transaction_id IN deletion_transactions",
		"DELETE FROM idempotency WHERE transaction_id IN deletion_transactions",
		"DELETE FROM card_import_lines WHERE transaction_id IN deletion_transactions",
		"UPDATE card_installments SET transaction_id=NULL WHERE transaction_id IN deletion_transactions",
		"UPDATE planning_provisions SET transaction_id=NULL WHERE transaction_id IN deletion_transactions",
		"UPDATE financing_payments SET transaction_id=NULL WHERE transaction_id IN deletion_transactions",
		`UPDATE card_invoices SET payment_transaction_id=NULL,
			status=CASE WHEN status='paid' THEN 'open' ELSE status END
			WHERE payment_transaction_id IN deletion_transactions`,
		"DELETE FROM transactions WHERE id IN deletion_transactions",
		"DROP TABLE deletion_transactions",
	} {
		if _, err = tx.Exec(query); err != nil {
			return err
		}
	}
	if card {
		for _, query := range []string{
			`DELETE FROM invoice_line_shares WHERE line_id IN
				(SELECT l.id FROM card_installments l JOIN card_invoices i ON i.id=l.invoice_id WHERE i.card_id=?)`,
			`DELETE FROM shared_invoice_lines WHERE line_id IN
				(SELECT l.id FROM card_installments l JOIN card_invoices i ON i.id=l.invoice_id WHERE i.card_id=?)`,
			"DELETE FROM card_invoices WHERE card_id=?",
			"DELETE FROM card_purchase_requests WHERE card_id=?",
			"DELETE FROM cards WHERE id=?",
		} {
			if _, err = tx.Exec(query, id); err != nil {
				return err
			}
		}
		if clearing.Valid {
			_, err = tx.Exec(`DELETE FROM accounts WHERE id=?1 AND archived=1
				AND NOT EXISTS (SELECT 1 FROM transactions WHERE account_id=?1 OR destination_id=?1)
				AND NOT EXISTS (SELECT 1 FROM cards WHERE clearing_account_id=?1)
				AND NOT EXISTS (SELECT 1 FROM recurring_rules WHERE account_id=?1)
				AND NOT EXISTS (SELECT 1 FROM financings WHERE account_id=?1)
				AND NOT EXISTS (SELECT 1 FROM savings_jars WHERE account_id=?1)`, clearing.Int64)
		}
	} else {
		for _, query := range []string{
			"UPDATE financings SET account_id=NULL WHERE account_id=?",
			"DELETE FROM recurring_rules WHERE account_id=?",
			"DELETE FROM accounts WHERE id=?",
		} {
			if _, err = tx.Exec(query, id); err != nil {
				return err
			}
		}
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO audit(user_id,entity,entity_id,action) VALUES(?,?,?,'delete')", u.ID, entity, id); err != nil {
		return err
	}
	return tx.Commit()
}
