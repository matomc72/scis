package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type Customer struct {
	Account, Kind                        string
	FirstName, LastName, Business        string
	Address1, Address2, City, State, Zip string
	Phone, Email                         string
	Flags                                []string
	Location, CreatedBy                  string
	CreatedAt                            time.Time
}

// DisplayName is "LAST, FIRST" for consumers and the business name for businesses.
func (c Customer) DisplayName() string {
	if c.Kind == "B" && c.Business != "" {
		return c.Business
	}
	if c.FirstName == "" {
		return c.LastName
	}
	return c.LastName + ", " + c.FirstName
}

// ReceiptName is "FIRST LAST" (receipts print it that way).
func (c Customer) ReceiptName() string {
	if c.Kind == "B" && c.Business != "" {
		return c.Business
	}
	return strings.TrimSpace(c.FirstName + " " + c.LastName)
}

// Generic "Stratford Customer" accounts for customers who refuse to give
// details. Using one needs a supervisor override (endorsement SO).
const (
	GenericConsumer = "42"
	GenericBusiness = "52"
)

// IsGeneric reports whether this is one of the generic accounts.
func (c Customer) IsGeneric() bool { return IsGenericAccount(c.Account) }

func IsGenericAccount(a string) bool { return a == GenericConsumer || a == GenericBusiness }

func (c Customer) HasFlag(f string) bool {
	for _, x := range c.Flags {
		if x == f {
			return true
		}
	}
	return false
}

// NewAccountNumber makes C-01-######### or B-01-#########-00-0000
// (business main account: sub-account 00, user 0000 = place holder).
func NewAccountNumber(kind string) string {
	if kind == "B" {
		return "B-01-" + randDigits(9) + "-00-0000"
	}
	return "C-01-" + randDigits(9)
}

const custCols = `account, kind, first_name, last_name, business, address1, address2, city, state, zip, phone, email,
	flags, location, created_by, created_at`

func scanCustomer(row pgx.Row) (Customer, error) {
	var c Customer
	err := row.Scan(&c.Account, &c.Kind, &c.FirstName, &c.LastName, &c.Business, &c.Address1, &c.Address2, &c.City,
		&c.State, &c.Zip, &c.Phone, &c.Email, &c.Flags, &c.Location, &c.CreatedBy, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// CreateCustomer assigns a random account number (retrying on the rare clash).
func (s *Store) CreateCustomer(ctx context.Context, c *Customer) error {
	for tries := 0; tries < 10; tries++ {
		c.Account = NewAccountNumber(c.Kind)
		err := s.DB.QueryRow(ctx, `INSERT INTO customers (account, kind, first_name, last_name, business, address1, address2,
			city, state, zip, phone, email, flags, location, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING created_at`,
			c.Account, c.Kind, c.FirstName, c.LastName, c.Business, c.Address1, c.Address2, c.City, c.State, c.Zip,
			c.Phone, c.Email, nonNil(c.Flags), c.Location, c.CreatedBy).Scan(&c.CreatedAt)
		if isUnique(err) {
			continue
		}
		return err
	}
	return errors.New("could not assign a unique account number")
}

func (s *Store) UpdateCustomer(ctx context.Context, c Customer) error {
	_, err := s.DB.Exec(ctx, `UPDATE customers SET first_name=$2, last_name=$3, business=$4, address1=$5, address2=$6,
		city=$7, state=$8, zip=$9, phone=$10, email=$11, flags=$12, updated_at=now() WHERE account=$1`,
		c.Account, c.FirstName, c.LastName, c.Business, c.Address1, c.Address2, c.City, c.State, c.Zip, c.Phone, c.Email,
		nonNil(c.Flags))
	return err
}

func (s *Store) Customer(ctx context.Context, account string) (Customer, error) {
	return scanCustomer(s.DB.QueryRow(ctx, `SELECT `+custCols+` FROM customers WHERE account=$1`, strings.ToUpper(account)))
}

// FindCustomers searches by account number, phone (digits) or name prefix.
func (s *Store) FindCustomers(ctx context.Context, q string, limit int) ([]Customer, error) {
	q = strings.ToUpper(strings.TrimSpace(q))
	if q == "" {
		return nil, nil
	}
	digits := onlyDigits(q)
	var rows pgx.Rows
	var err error
	switch {
	case strings.HasPrefix(q, "C-") || strings.HasPrefix(q, "B-"):
		rows, err = s.DB.Query(ctx, `SELECT `+custCols+` FROM customers WHERE account LIKE $1 ORDER BY account LIMIT $2`, q+"%", limit)
	case len(digits) >= 7 && len(digits) == len(strings.ReplaceAll(strings.ReplaceAll(q, "-", ""), " ", "")):
		rows, err = s.DB.Query(ctx, `SELECT `+custCols+` FROM customers WHERE phone LIKE $1 ORDER BY last_name, first_name LIMIT $2`, digits+"%", limit)
	default:
		last, first, _ := strings.Cut(q, ",")
		rows, err = s.DB.Query(ctx, `SELECT `+custCols+` FROM customers
			WHERE (upper(last_name) LIKE $1 AND upper(first_name) LIKE $2) OR upper(business) LIKE $3
			ORDER BY business, last_name, first_name LIMIT $4`,
			strings.TrimSpace(last)+"%", strings.TrimSpace(first)+"%", q+"%", limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Customer
	for rows.Next() {
		c, err := scanCustomer(rows)
		if err != nil {
			return nil, err
		}
		if c.IsGeneric() { // only reachable by typing 42 or 52 at a sale
			continue
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
