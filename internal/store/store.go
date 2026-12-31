// Package store is SCIS's PostgreSQL layer.
package store

import (
	"context"
	"crypto/rand"
	"embed"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	DB *pgxpool.Pool
}

var ErrNotFound = errors.New("not found")

func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{DB: pool}, nil
}

func (s *Store) Close() { s.DB.Close() }

// Migrate applies any embedded migration not yet recorded.
func (s *Store) Migrate(ctx context.Context) ([]string, error) {
	if _, err := s.DB.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return nil, err
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	var applied []string
	for _, n := range names {
		var exists bool
		if err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, n).Scan(&exists); err != nil {
			return applied, err
		}
		if exists {
			continue
		}
		sql, _ := migrations.ReadFile("migrations/" + n)
		tx, err := s.DB.Begin(ctx)
		if err != nil {
			return applied, err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			tx.Rollback(ctx)
			return applied, fmt.Errorf("%s: %w", n, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(name) VALUES ($1)`, n); err != nil {
			tx.Rollback(ctx)
			return applied, err
		}
		if err := tx.Commit(ctx); err != nil {
			return applied, err
		}
		applied = append(applied, n)
	}
	return applied, nil
}

// Audit records an event. Failures are returned but callers usually log them.
func (s *Store) Audit(ctx context.Context, user, terminal, code, detail string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO audit_log (username, terminal, code, detail) VALUES ($1,$2,$3,$4)`,
		user, terminal, code, detail)
	return err
}

// randDigits returns n random decimal digits (first digit never 0).
func randDigits(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		max := int64(10)
		if i == 0 {
			max = 9
		}
		v, _ := rand.Int(rand.Reader, big.NewInt(max))
		d := v.Int64()
		if i == 0 {
			d++
		}
		b.WriteByte(byte('0' + d))
	}
	return b.String()
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// ---------------------------------------------------------------- locations

type Location struct {
	Code, Kind, Name, Address1, City, State, Zip, Phone, Manager string
	TimeZone                                                     string // IANA name
	TaxRateBP                                                    int
	IsTest                                                       bool
}

func (s *Store) Location(ctx context.Context, code string) (Location, error) {
	var l Location
	err := s.DB.QueryRow(ctx, `SELECT code, kind, name, address1, city, state, zip, phone, manager, tax_rate_bp, is_test,
		time_zone FROM locations WHERE code=$1`, code).Scan(&l.Code, &l.Kind, &l.Name, &l.Address1, &l.City, &l.State, &l.Zip,
		&l.Phone, &l.Manager, &l.TaxRateBP, &l.IsTest, &l.TimeZone)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, ErrNotFound
	}
	return l, err
}

// Zone returns the location's time zone. A bad or missing name falls back to
// America/New_York (where the company starts) rather than the server clock.
func (l Location) Zone() *time.Location {
	if z, err := time.LoadLocation(l.TimeZone); err == nil && l.TimeZone != "" {
		return z
	}
	z, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.UTC
	}
	return z
}

// ManagerName is who prints as the location's manager: the location's own
// manager field if someone set it, otherwise the active General Manager
// (job 30-01-01) whose home is that location. Empty if there is none.
func (s *Store) ManagerName(ctx context.Context, l Location) (string, error) {
	if l.Manager != "" {
		return l.Manager, nil
	}
	var name string
	err := s.DB.QueryRow(ctx, `SELECT full_name FROM users WHERE home_location=$1 AND job_code='30-01-01' AND active
		ORDER BY created_at LIMIT 1`, l.Code).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

func (s *Store) SetLocationManager(ctx context.Context, code, name string) error {
	tag, err := s.DB.Exec(ctx, `UPDATE locations SET manager=$2 WHERE code=$1`, strings.ToUpper(code), strings.ToUpper(name))
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ---------------------------------------------------------------- terminals

type Terminal struct {
	ID, Location, Domain, Fingerprint, Printer, Drawer, Pinpad string
	Active                                                     bool
}

func (s *Store) TerminalByFingerprint(ctx context.Context, fp string) (Terminal, error) {
	return s.terminal(ctx, `key_fingerprint=$1`, fp)
}

func (s *Store) Terminal(ctx context.Context, id string) (Terminal, error) {
	return s.terminal(ctx, `terminal_id=$1`, id)
}

func (s *Store) terminal(ctx context.Context, where string, arg any) (Terminal, error) {
	var t Terminal
	var fp *string
	err := s.DB.QueryRow(ctx, `SELECT terminal_id, location, domain, key_fingerprint, printer, drawer, pinpad, active
		FROM terminals WHERE `+where, arg).Scan(&t.ID, &t.Location, &t.Domain, &fp, &t.Printer, &t.Drawer, &t.Pinpad, &t.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	if fp != nil {
		t.Fingerprint = *fp
	}
	return t, err
}

func (s *Store) AddTerminal(ctx context.Context, t Terminal) error {
	var fp any
	if t.Fingerprint != "" {
		fp = t.Fingerprint
	}
	_, err := s.DB.Exec(ctx, `INSERT INTO terminals (terminal_id, location, domain, key_fingerprint, printer, drawer, pinpad)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (terminal_id) DO UPDATE SET location=EXCLUDED.location, domain=EXCLUDED.domain,
		  key_fingerprint=EXCLUDED.key_fingerprint, printer=EXCLUDED.printer, drawer=EXCLUDED.drawer,
		  pinpad=EXCLUDED.pinpad, active=true`,
		t.ID, t.Location, t.Domain, fp, t.Printer, t.Drawer, t.Pinpad)
	return err
}

// ---------------------------------------------------------------- users

type User struct {
	Username, FullName, JobCode, JobTitle, HomeLocation string
	First, Middle, Last                                 string
	OperatorNo                                          int // 1-9999; 0 = assign the next one
	Domains, Subsystems, Endorsements, Menus            []string
	Locked, Active                                      bool
}

// ScreenName is "Michael A. Tomc": first, middle initial (if any), last,
// in mixed case as the owner asked for the line-2 operator display.
func (u User) ScreenName() string {
	parts := []string{u.First}
	if m := strings.TrimSpace(u.Middle); m != "" {
		r := []rune(m)
		parts = append(parts, string(r[0])+".")
	}
	parts = append(parts, u.Last)
	name := strings.TrimSpace(strings.Join(parts, " "))
	if u.First == "" && u.Last == "" {
		name = u.FullName
	}
	words := strings.Fields(strings.ToLower(name))
	for i, w := range words {
		r := []rune(w)
		words[i] = strings.ToUpper(string(r[0])) + string(r[1:])
		// keep hyphenated and O'Name style surnames readable
		for _, sep := range []string{"-", "'"} {
			if j := strings.Index(words[i], sep); j >= 0 && j+1 < len(words[i]) {
				words[i] = words[i][:j+1] + strings.ToUpper(words[i][j+1:j+2]) + words[i][j+2:]
			}
		}
	}
	return strings.Join(words, " ")
}

// OperatorLine is "Michael A. Tomc - matomc - 1756".
func (u User) OperatorLine() string {
	return fmt.Sprintf("%s - %s - %04d", u.ScreenName(), strings.ToLower(u.Username), u.OperatorNo)
}

func (u User) Has(menu string) bool {
	for _, m := range u.Menus {
		if m == menu {
			return true
		}
	}
	return false
}

func (u User) Endorsed(e string) bool {
	for _, x := range u.Endorsements {
		if x == e {
			return true
		}
	}
	return false
}

func (u User) InDomain(d string) bool {
	for _, x := range u.Domains {
		if x == d {
			return true
		}
	}
	return false
}

func (u User) InSubsystem(d string) bool {
	for _, x := range u.Subsystems {
		if x == d {
			return true
		}
	}
	return false
}

func (s *Store) User(ctx context.Context, username string) (User, error) {
	var u User
	err := s.DB.QueryRow(ctx, `SELECT u.username, u.full_name, u.first_name, u.middle_name, u.last_name, u.operator_no,
		u.job_code, j.title, u.home_location, u.domains, u.subsystems, u.endorsements, j.menus, u.locked, u.active
		FROM users u JOIN job_codes j ON j.code=u.job_code WHERE u.username=$1`, strings.ToUpper(username)).
		Scan(&u.Username, &u.FullName, &u.First, &u.Middle, &u.Last, &u.OperatorNo, &u.JobCode, &u.JobTitle,
			&u.HomeLocation, &u.Domains, &u.Subsystems, &u.Endorsements, &u.Menus, &u.Locked, &u.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (s *Store) AddUser(ctx context.Context, u User, password string) error {
	if len(password) < 12 {
		return errors.New("password must be at least 12 characters")
	}
	if u.First == "" || u.Last == "" {
		return errors.New("first and last name are required")
	}
	if u.OperatorNo < 0 || u.OperatorNo > 9999 {
		return errors.New("operator number must be 1-9999")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	up := strings.ToUpper
	full := strings.Join(strings.Fields(up(u.First+" "+u.Middle+" "+u.Last)), " ")
	var op any // NULL lets the column default pick the next number
	if u.OperatorNo > 0 {
		op = u.OperatorNo
	}
	// An automatic number can land on one somebody typed in by hand; skip
	// past it (a few tries is plenty at this size).
	for tries := 0; ; tries++ {
		_, err = s.DB.Exec(ctx, `INSERT INTO users (username, full_name, first_name, middle_name, last_name, operator_no,
			job_code, home_location, domains, subsystems, endorsements, password_hash)
			VALUES ($1,$2,$3,$4,$5,COALESCE($6::int, nextval('operator_no_seq')::int),$7,$8,$9,$10,$11,$12)`,
			up(u.Username), full, up(u.First), up(u.Middle), up(u.Last), op, u.JobCode, u.HomeLocation,
			u.Domains, u.Subsystems, u.Endorsements, string(h))
		var pg *pgconn.PgError
		if op == nil && tries < 50 && errors.As(err, &pg) && pg.ConstraintName == "users_operator_no_key" {
			continue
		}
		if errors.As(err, &pg) && pg.ConstraintName == "users_operator_no_key" {
			return fmt.Errorf("operator number %d is already taken", u.OperatorNo)
		}
		return err
	}
}

func (s *Store) SetPassword(ctx context.Context, username, password string) error {
	if len(password) < 12 {
		return errors.New("password must be at least 12 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	tag, err := s.DB.Exec(ctx, `UPDATE users SET password_hash=$2, failed_logons=0, locked=false WHERE username=$1`,
		strings.ToUpper(username), string(h))
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// MaxFailedLogons is the 2018 lockout rule: the 5th bad password locks (L03LO).
const MaxFailedLogons = 5

// Logon results.
var (
	ErrBadLogon = errors.New("L01E")  // username/password incorrect
	ErrLocked   = errors.New("L03LO") // account locked out
)

// dummyHash keeps timing similar for unknown usernames.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-password-xx"), 12)

// CheckLogon verifies a password, counting failures and locking at 5.
func (s *Store) CheckLogon(ctx context.Context, username, password string) (User, error) {
	username = strings.ToUpper(strings.TrimSpace(username))
	var hash string
	var failed int
	var locked, active bool
	err := s.DB.QueryRow(ctx, `SELECT password_hash, failed_logons, locked, active FROM users WHERE username=$1`, username).
		Scan(&hash, &failed, &locked, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return User{}, ErrBadLogon
	}
	if err != nil {
		return User{}, err
	}
	if locked {
		return User{}, ErrLocked
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil || !active {
		failed++
		lock := failed >= MaxFailedLogons
		s.DB.Exec(ctx, `UPDATE users SET failed_logons=$2, locked=$3 WHERE username=$1`, username, failed, lock)
		if lock {
			return User{}, ErrLocked
		}
		return User{}, ErrBadLogon
	}
	s.DB.Exec(ctx, `UPDATE users SET failed_logons=0 WHERE username=$1`, username)
	return s.User(ctx, username)
}

func (s *Store) Unlock(ctx context.Context, username string) error {
	tag, err := s.DB.Exec(ctx, `UPDATE users SET failed_logons=0, locked=false WHERE username=$1`, strings.ToUpper(username))
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ---------------------------------------------------------------- items

type Item struct {
	No                             int
	Description, Tax, Status       string
	PriceCents                     int64
	EnterPrice, EnterDesc, Service bool
}

func (s *Store) Item(ctx context.Context, no int) (Item, error) {
	var it Item
	err := s.DB.QueryRow(ctx, `SELECT item_no, description, tax, status, price_cents, enter_price, enter_desc, service
		FROM items WHERE item_no=$1`, no).Scan(&it.No, &it.Description, &it.Tax, &it.Status, &it.PriceCents,
		&it.EnterPrice, &it.EnterDesc, &it.Service)
	if errors.Is(err, pgx.ErrNoRows) {
		return it, ErrNotFound
	}
	return it, err
}

func (s *Store) LaborItems(ctx context.Context) ([]Item, error) {
	rows, err := s.DB.Query(ctx, `SELECT item_no, description, tax, status, price_cents, enter_price, enter_desc, service
		FROM items WHERE item_no IN (17,18,19) ORDER BY item_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.No, &it.Description, &it.Tax, &it.Status, &it.PriceCents, &it.EnterPrice, &it.EnterDesc, &it.Service); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// now is replaceable in tests.
var now = time.Now
