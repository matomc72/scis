package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// A Sale is a transaction (TC-#########, merchandise, paid in full) or an
// invoice (I-#########, device work or business services).
type Sale struct {
	DocNo, DocKind                      string
	Account                             string // always set: no walk-ins
	OverrideBy                          string // supervisor who allowed a generic account
	Location, Terminal, User            string
	WONo                                string
	SubtotalCents, TaxCents, TotalCents int64
	TaxRateBP                           int
	Simulated                           bool
	Env                                 string
	CreatedAt                           time.Time
	Lines                               []SaleLine
	Tenders                             []Tender
}

type SaleLine struct {
	LC          string
	ItemNo      int
	Description string
	Qty         int
	Tax         string
	PriceCents  int64
	TotalCents  int64
}

type Tender struct {
	Kind                                   string // CASH, CARD, CHECK
	AmountCents, ChangeCents               int64
	CardBrand, CardLast4, AuthCode, Result string
	Simulated                              bool
}

// Totals fills line totals, subtotal, tax and total. Tax is computed on the
// sum of taxable lines (T1), rounded half-up to the cent.
func (s *Sale) Totals() {
	var sub, taxable int64
	for i := range s.Lines {
		l := &s.Lines[i]
		l.TotalCents = int64(l.Qty) * l.PriceCents
		sub += l.TotalCents
		if l.Tax == "T1" {
			taxable += l.TotalCents
		}
	}
	s.SubtotalCents = sub
	s.TaxCents = RoundDiv(taxable*int64(s.TaxRateBP), 10000)
	s.TotalCents = sub + s.TaxCents
}

// RoundDiv divides rounding half away from zero.
func RoundDiv(n, d int64) int64 {
	if n < 0 {
		return -RoundDiv(-n, d)
	}
	return (n + d/2) / d
}

func docPrefix(kind string) string {
	if kind == "INVOICE" {
		return "I-"
	}
	return "TC-"
}

// SaveSale stores a finished sale with its lines and tenders in one
// transaction, assigning a random document number.
func (s *Store) SaveSale(ctx context.Context, sale *Sale) error {
	if sale.DocKind != "TRANSACTION" && sale.DocKind != "INVOICE" {
		return errors.New("bad document kind")
	}
	for tries := 0; tries < 10; tries++ {
		sale.DocNo = docPrefix(sale.DocKind) + randDigits(9)
		err := s.saveSaleOnce(ctx, sale)
		if isUnique(err) {
			continue
		}
		return err
	}
	return errors.New("could not assign a unique document number")
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) saveSaleOnce(ctx context.Context, sale *Sale) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if sale.Account == "" {
		return errors.New("a sale needs a customer account")
	}
	if IsGenericAccount(sale.Account) && sale.OverrideBy == "" {
		return errors.New("a generic account needs a supervisor override")
	}
	err = tx.QueryRow(ctx, `INSERT INTO sales (doc_no, doc_kind, account, location, terminal, username, wo_no,
		subtotal_cents, tax_cents, total_cents, tax_rate_bp, simulated, env, override_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING created_at`,
		sale.DocNo, sale.DocKind, sale.Account, sale.Location, sale.Terminal, sale.User, nullable(sale.WONo),
		sale.SubtotalCents, sale.TaxCents, sale.TotalCents, sale.TaxRateBP, sale.Simulated, sale.Env, sale.OverrideBy).Scan(&sale.CreatedAt)
	if err != nil {
		return err
	}
	for i, l := range sale.Lines {
		if _, err := tx.Exec(ctx, `INSERT INTO sale_lines (doc_no, line_no, lc, item_no, description, qty, tax, price_cents, total_cents)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, sale.DocNo, i+1, l.LC, l.ItemNo, l.Description, l.Qty, l.Tax, l.PriceCents, l.TotalCents); err != nil {
			return err
		}
	}
	for i, t := range sale.Tenders {
		if _, err := tx.Exec(ctx, `INSERT INTO tenders (doc_no, seq, kind, amount_cents, change_cents, card_brand, card_last4,
			auth_code, result, simulated) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			sale.DocNo, i+1, t.Kind, t.AmountCents, t.ChangeCents, t.CardBrand, t.CardLast4, t.AuthCode, t.Result, t.Simulated); err != nil {
			return err
		}
	}
	if sale.WONo != "" {
		var from string
		if err := tx.QueryRow(ctx, `SELECT status FROM work_orders WHERE wo_no=$1 FOR UPDATE`, sale.WONo).Scan(&from); err != nil {
			return err
		}
		if from != "RP" {
			return ErrBadMove
		}
		if _, err := tx.Exec(ctx, `UPDATE work_orders SET status='PU', updated_at=now() WHERE wo_no=$1`, sale.WONo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO work_order_log (wo_no, from_status, to_status, note, username, terminal)
			VALUES ($1,'RP','PU',$2,$3,$4)`, sale.WONo, "PICKED UP ON "+sale.DocNo, sale.User, sale.Terminal); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) Sale(ctx context.Context, docNo string) (Sale, error) {
	var sale Sale
	var acct, wo *string
	err := s.DB.QueryRow(ctx, `SELECT doc_no, doc_kind, account, location, terminal, username, wo_no, subtotal_cents,
		tax_cents, total_cents, tax_rate_bp, simulated, env, created_at, override_by FROM sales WHERE doc_no=$1`, docNo).
		Scan(&sale.DocNo, &sale.DocKind, &acct, &sale.Location, &sale.Terminal, &sale.User, &wo, &sale.SubtotalCents,
			&sale.TaxCents, &sale.TotalCents, &sale.TaxRateBP, &sale.Simulated, &sale.Env, &sale.CreatedAt, &sale.OverrideBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return sale, ErrNotFound
	}
	if err != nil {
		return sale, err
	}
	if acct != nil {
		sale.Account = *acct
	}
	if wo != nil {
		sale.WONo = *wo
	}
	rows, err := s.DB.Query(ctx, `SELECT lc, item_no, description, qty, tax, price_cents, total_cents FROM sale_lines
		WHERE doc_no=$1 ORDER BY line_no`, docNo)
	if err != nil {
		return sale, err
	}
	for rows.Next() {
		var l SaleLine
		if err := rows.Scan(&l.LC, &l.ItemNo, &l.Description, &l.Qty, &l.Tax, &l.PriceCents, &l.TotalCents); err != nil {
			rows.Close()
			return sale, err
		}
		sale.Lines = append(sale.Lines, l)
	}
	rows.Close()
	rows, err = s.DB.Query(ctx, `SELECT kind, amount_cents, change_cents, card_brand, card_last4, auth_code, result, simulated
		FROM tenders WHERE doc_no=$1 ORDER BY seq`, docNo)
	if err != nil {
		return sale, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Tender
		if err := rows.Scan(&t.Kind, &t.AmountCents, &t.ChangeCents, &t.CardBrand, &t.CardLast4, &t.AuthCode, &t.Result, &t.Simulated); err != nil {
			return sale, err
		}
		sale.Tenders = append(sale.Tenders, t)
	}
	return sale, rows.Err()
}
