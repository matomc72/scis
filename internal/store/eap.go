package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Education Accreditation Program (EAP) and Professional Development
// Accreditation Program (PDAP), after the 2018 SwayTECH HR documents:
// tuition back by grade, a GPA bonus per semester and part of the book
// cost for an employee, spouse or child; exam and renewal fees for approved
// IT certifications. HR enters the turn-in form, someone else with the EA
// endorsement approves it, and approved claims go to payroll in an export.

var (
	ErrEAPActive    = errors.New("E02E") // employee already has an active EAP account
	ErrEAPSemester  = errors.New("E04E") // a transcript for that semester is already in
	ErrClaimDecided = errors.New("E08E") // claim is no longer waiting for approval
	ErrSelfApproval = errors.New("E07E") // approver is the employee or entered it
	ErrNoActiveEAP  = errors.New("E03E") // no active EAP account
)

var Grades = []string{"A", "B", "C", "D", "F"}

// GradePoints on the 4.0 scale the 2018 turn-in form uses.
func GradePoints(g string) int {
	switch g {
	case "A":
		return 4
	case "B":
		return 3
	case "C":
		return 2
	case "D":
		return 1
	}
	return 0
}

type EAPPlan struct {
	FTGradePct, PTGradePct []int   // A B C D F
	FTGPABonus, PTGPABonus []int64 // 4.0+, 3.0-3.99, 2.0-2.99, 1.0-1.99
	FTBooksPct, PTBooksPct int
	TaxFreeCap             int64
}

type EAPAccount struct {
	No, Username, StudentName, Relation, SchoolName, SchoolAddress string
	Status, InactiveReason, OpenedBy, ClosedBy                     string
	OpenedAt                                                       time.Time
}

type EAPClass struct {
	Name, Subject string
	Credits       int
	PriceCents    int64 // per credit hour
	Grade         string
	AwardCents    int64
}

type EAPClaim struct {
	No, Program, Username, AccountNo, Relation string
	Semester, SchoolYear, Enrollment           string
	GPA                                        int // hundredths
	TuitionCents, TuitionAward, GPABonus       int64
	BooksCents, BooksAward                     int64
	CertIssuer, CertName, CertActivity         string
	LicenseNo                                  string
	PassedOn                                   time.Time
	FeeCents, TotalCents, TaxableCents         int64
	Status                                     string
	EnteredBy                                  string
	EnteredOperator                            int
	EnteredAt                                  time.Time
	DecidedBy                                  string
	DecidedOperator                            int
	DecidedAt                                  time.Time
	TaxYear                                    int
	DenyReason, ExportBatch                    string
	Classes                                    []EAPClass
	// filled in by EAPClaim for screens and paper
	Employee User
	Account  EAPAccount
}

func pctOf(c int64, pct int) int64 { return (c*int64(pct) + 50) / 100 } // half a cent rounds up

// GPABand is the index into the GPA bonus list, or -1 for no bonus.
func GPABand(gpa int) int {
	switch {
	case gpa >= 400:
		return 0
	case gpa >= 300:
		return 1
	case gpa >= 200:
		return 2
	case gpa >= 100:
		return 3
	}
	return -1
}

// ComputeEAP works out a semester claim from its classes: each class pays
// credits x price per credit hour x the grade percentage (only tuition; no
// lab or support fees), plus the GPA bonus and the books percentage.
// Full-time and part-time use their own scales.
func ComputeEAP(p EAPPlan, c *EAPClaim) {
	pct, bonus, books := p.FTGradePct, p.FTGPABonus, p.FTBooksPct
	if c.Enrollment == "PART-TIME" {
		pct, bonus, books = p.PTGradePct, p.PTGPABonus, p.PTBooksPct
	}
	c.TuitionCents, c.TuitionAward = 0, 0
	credits, points := 0, 0
	for i := range c.Classes {
		cl := &c.Classes[i]
		cost := int64(cl.Credits) * cl.PriceCents
		gi := strings.Index("ABCDF", cl.Grade)
		if gi < 0 {
			gi = 4
		}
		cl.AwardCents = pctOf(cost, pct[gi])
		c.TuitionCents += cost
		c.TuitionAward += cl.AwardCents
		credits += cl.Credits
		points += GradePoints(cl.Grade) * cl.Credits
	}
	c.GPA = 0
	if credits > 0 {
		c.GPA = points * 100 / credits // truncated: 3.996 is 3.99, not 4.0
	}
	c.GPABonus = 0
	if b := GPABand(c.GPA); b >= 0 && len(c.Classes) > 0 {
		c.GPABonus = bonus[b]
	}
	c.BooksAward = pctOf(c.BooksCents, books)
	c.TotalCents = c.TuitionAward + c.GPABonus + c.BooksAward
}

// Taxable splits an approved claim (PLACEHOLDER rules for a tax pro to
// confirm): the employee's own tuition and books are tax-free up to the
// yearly cap (IRS section 127) less what was already approved tax-free that
// calendar year; the GPA bonus is a cash award and taxable; a spouse's or
// child's award is taxable; PDAP exam fees for the employee's job are
// treated as tax-free (working-condition fringe).
func Taxable(c EAPClaim, capCents, usedThisYear int64) int64 {
	if c.Program == "PDAP" {
		return 0
	}
	if c.Relation != "SELF" {
		return c.TotalCents
	}
	free := c.TuitionAward + c.BooksAward
	room := capCents - usedThisYear
	if room < 0 {
		room = 0
	}
	if free > room {
		free = room
	}
	return c.TotalCents - free
}

// SchoolYear for a date: August starts a new school year (2026-2027).
func SchoolYear(t time.Time) string {
	y := t.Year()
	if t.Month() < time.August {
		y--
	}
	return fmt.Sprintf("%d-%d", y, y+1)
}

// ------------------------------------------------------------------ database

func (s *Store) EAPPlan(ctx context.Context) (EAPPlan, error) {
	var p EAPPlan
	err := s.DB.QueryRow(ctx, `SELECT ft_grade_pct, pt_grade_pct, ft_gpa_bonus_cents, pt_gpa_bonus_cents,
		ft_books_pct, pt_books_pct, tax_free_cap_cents FROM eap_plan`).
		Scan(&p.FTGradePct, &p.PTGradePct, &p.FTGPABonus, &p.PTGPABonus, &p.FTBooksPct, &p.PTBooksPct, &p.TaxFreeCap)
	return p, err
}

func (s *Store) SetEAPPlan(ctx context.Context, p EAPPlan) error {
	if len(p.FTGradePct) != 5 || len(p.PTGradePct) != 5 || len(p.FTGPABonus) != 4 || len(p.PTGPABonus) != 4 {
		return errors.New("grade lists need 5 values (A B C D F) and GPA lists 4 (4.0, 3.0, 2.0, 1.0)")
	}
	_, err := s.DB.Exec(ctx, `UPDATE eap_plan SET ft_grade_pct=$1, pt_grade_pct=$2, ft_gpa_bonus_cents=$3,
		pt_gpa_bonus_cents=$4, ft_books_pct=$5, pt_books_pct=$6, tax_free_cap_cents=$7`,
		p.FTGradePct, p.PTGradePct, p.FTGPABonus, p.PTGPABonus, p.FTBooksPct, p.PTBooksPct, p.TaxFreeCap)
	return err
}

const eapAccountCols = `account_no, username, student_name, relation, school_name, school_address, status,
	inactive_reason, opened_by, closed_by, opened_at`

func scanEAPAccount(r pgx.Row) (EAPAccount, error) {
	var a EAPAccount
	err := r.Scan(&a.No, &a.Username, &a.StudentName, &a.Relation, &a.SchoolName, &a.SchoolAddress, &a.Status,
		&a.InactiveReason, &a.OpenedBy, &a.ClosedBy, &a.OpenedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// ActiveEAPAccount is the employee's one active school account.
func (s *Store) ActiveEAPAccount(ctx context.Context, username string) (EAPAccount, error) {
	return scanEAPAccount(s.DB.QueryRow(ctx, `SELECT `+eapAccountCols+` FROM eap_accounts
		WHERE username=$1 AND status='ACTIVE'`, strings.ToUpper(username)))
}

func (s *Store) EAPAccounts(ctx context.Context, username string) ([]EAPAccount, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+eapAccountCols+` FROM eap_accounts WHERE username=$1
		ORDER BY status, opened_at DESC`, strings.ToUpper(username))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EAPAccount
	for rows.Next() {
		a, err := scanEAPAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// OpenEAPAccount gives the account a random EA-######### number.
func (s *Store) OpenEAPAccount(ctx context.Context, a *EAPAccount) error {
	for tries := 0; tries < 5; tries++ {
		a.No = "EA-" + randDigits(9)
		_, err := s.DB.Exec(ctx, `INSERT INTO eap_accounts (account_no, username, student_name, relation, school_name,
			school_address, opened_by) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			a.No, a.Username, a.StudentName, a.Relation, a.SchoolName, a.SchoolAddress, a.OpenedBy)
		if isUnique(err) {
			if _, e := s.ActiveEAPAccount(ctx, a.Username); e == nil {
				return ErrEAPActive
			}
			continue
		}
		if err == nil {
			a.Status = "ACTIVE"
		}
		return err
	}
	return errors.New("could not pick a free account number")
}

func (s *Store) CloseEAPAccount(ctx context.Context, no, reason, by string) error {
	tag, err := s.DB.Exec(ctx, `UPDATE eap_accounts SET status='INACTIVE', inactive_reason=$2, closed_by=$3,
		closed_at=now() WHERE account_no=$1 AND status='ACTIVE'`, no, reason, by)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SubmitEAPClaim saves a turn-in form (EAP with its classes, or PDAP) as
// SUBMITTED with a random EAP-/PDAP-######### number.
func (s *Store) SubmitEAPClaim(ctx context.Context, c *EAPClaim) error {
	for tries := 0; tries < 5; tries++ {
		c.No = c.Program + "-" + randDigits(9)
		err := s.insertClaim(ctx, c)
		if isUnique(err) {
			var n int
			s.DB.QueryRow(ctx, `SELECT count(*) FROM eap_claims WHERE claim_no=$1`, c.No).Scan(&n)
			if n == 0 {
				return ErrEAPSemester
			}
			continue
		}
		if err == nil {
			c.Status = "SUBMITTED"
		}
		return err
	}
	return errors.New("could not pick a free claim number")
}

func (s *Store) insertClaim(ctx context.Context, c *EAPClaim) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var acct, passed any
	if c.AccountNo != "" {
		acct = c.AccountNo
	}
	if !c.PassedOn.IsZero() {
		passed = c.PassedOn
	}
	if c.Program == "EAP" {
		// the account must still be active and belong to this employee
		var ok bool
		err := tx.QueryRow(ctx, `SELECT true FROM eap_accounts WHERE account_no=$1 AND username=$2 AND status='ACTIVE'
			FOR SHARE`, c.AccountNo, c.Username).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoActiveEAP
		} else if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO eap_claims (claim_no, program, username, account_no, relation, semester,
		school_year, enrollment, gpa_hundredths, tuition_cents, tuition_award_cents, gpa_bonus_cents, books_cents,
		books_award_cents, cert_issuer, cert_name, cert_activity, license_no, passed_on, fee_cents, total_cents,
		entered_by, entered_operator)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`,
		c.No, c.Program, c.Username, acct, c.Relation, c.Semester, c.SchoolYear, c.Enrollment, c.GPA,
		c.TuitionCents, c.TuitionAward, c.GPABonus, c.BooksCents, c.BooksAward, c.CertIssuer, c.CertName,
		c.CertActivity, c.LicenseNo, passed, c.FeeCents, c.TotalCents, c.EnteredBy, c.EnteredOperator)
	if err != nil {
		return err
	}
	for i, cl := range c.Classes {
		if _, err := tx.Exec(ctx, `INSERT INTO eap_classes (claim_no, line_no, class_name, subject, credits,
			price_cents, grade, award_cents) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			c.No, i+1, cl.Name, cl.Subject, cl.Credits, cl.PriceCents, cl.Grade, cl.AwardCents); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

const claimCols = `claim_no, program, username, coalesce(account_no,''), relation, semester, school_year, enrollment,
	gpa_hundredths, tuition_cents, tuition_award_cents, gpa_bonus_cents, books_cents, books_award_cents,
	cert_issuer, cert_name, cert_activity, license_no, coalesce(passed_on, '0001-01-01'::date), fee_cents,
	total_cents, taxable_cents, status, entered_by, entered_operator, entered_at, decided_by, decided_operator,
	coalesce(decided_at, '0001-01-01'::timestamptz), tax_year, deny_reason, export_batch`

func scanClaim(r pgx.Row) (EAPClaim, error) {
	var c EAPClaim
	err := r.Scan(&c.No, &c.Program, &c.Username, &c.AccountNo, &c.Relation, &c.Semester, &c.SchoolYear,
		&c.Enrollment, &c.GPA, &c.TuitionCents, &c.TuitionAward, &c.GPABonus, &c.BooksCents, &c.BooksAward,
		&c.CertIssuer, &c.CertName, &c.CertActivity, &c.LicenseNo, &c.PassedOn, &c.FeeCents, &c.TotalCents,
		&c.TaxableCents, &c.Status, &c.EnteredBy, &c.EnteredOperator, &c.EnteredAt, &c.DecidedBy,
		&c.DecidedOperator, &c.DecidedAt, &c.TaxYear, &c.DenyReason, &c.ExportBatch)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	if c.PassedOn.Year() == 1 {
		c.PassedOn = time.Time{}
	}
	if c.DecidedAt.Year() == 1 {
		c.DecidedAt = time.Time{}
	}
	return c, err
}

// EAPClaim reads one claim with its classes, employee and account.
func (s *Store) EAPClaim(ctx context.Context, no string) (EAPClaim, error) {
	c, err := scanClaim(s.DB.QueryRow(ctx, `SELECT `+claimCols+` FROM eap_claims WHERE claim_no=$1`,
		strings.ToUpper(no)))
	if err != nil {
		return c, err
	}
	rows, err := s.DB.Query(ctx, `SELECT class_name, subject, credits, price_cents, grade, award_cents
		FROM eap_classes WHERE claim_no=$1 ORDER BY line_no`, c.No)
	if err != nil {
		return c, err
	}
	for rows.Next() {
		var cl EAPClass
		if err := rows.Scan(&cl.Name, &cl.Subject, &cl.Credits, &cl.PriceCents, &cl.Grade, &cl.AwardCents); err != nil {
			rows.Close()
			return c, err
		}
		c.Classes = append(c.Classes, cl)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, err
	}
	if c.Employee, err = s.User(ctx, c.Username); err != nil {
		return c, err
	}
	if c.AccountNo != "" {
		c.Account, err = scanEAPAccount(s.DB.QueryRow(ctx, `SELECT `+eapAccountCols+` FROM eap_accounts
			WHERE account_no=$1`, c.AccountNo))
	}
	return c, err
}

// EAPClaims lists claims by status ("" = all) and employee ("" = all),
// newest first.
func (s *Store) EAPClaims(ctx context.Context, status, username string) ([]EAPClaim, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+claimCols+` FROM eap_claims
		WHERE ($1='' OR status=$1) AND ($2='' OR username=$2) ORDER BY entered_at DESC, claim_no`,
		status, strings.ToUpper(username))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EAPClaim
	for rows.Next() {
		c, err := scanClaim(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ApproveEAPClaim approves a SUBMITTED claim and works out the taxable part
// against the employee's tax-free total for the calendar year. The approver
// can't be the employee or the person who entered the form. Claims for one
// employee are approved one at a time (row lock on the user) so the yearly
// cap can't be counted twice.
func (s *Store) ApproveEAPClaim(ctx context.Context, no, approver string, operator, year int) (EAPClaim, error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return EAPClaim{}, err
	}
	defer tx.Rollback(ctx)
	c, err := scanClaim(tx.QueryRow(ctx, `SELECT `+claimCols+` FROM eap_claims WHERE claim_no=$1 FOR UPDATE`, no))
	if err != nil {
		return c, err
	}
	if c.Status != "SUBMITTED" {
		return c, ErrClaimDecided
	}
	if strings.EqualFold(approver, c.Username) || strings.EqualFold(approver, c.EnteredBy) {
		return c, ErrSelfApproval
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE username=$1 FOR UPDATE`, c.Username); err != nil {
		return c, err
	}
	var used int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(total_cents - taxable_cents), 0) FROM eap_claims
		WHERE username=$1 AND program='EAP' AND relation='SELF' AND status IN ('APPROVED','EXPORTED') AND tax_year=$2`,
		c.Username, year).Scan(&used); err != nil {
		return c, err
	}
	var capCents int64
	if err := tx.QueryRow(ctx, `SELECT tax_free_cap_cents FROM eap_plan`).Scan(&capCents); err != nil {
		return c, err
	}
	c.TaxableCents = Taxable(c, capCents, used)
	if _, err := tx.Exec(ctx, `UPDATE eap_claims SET status='APPROVED', taxable_cents=$2, decided_by=$3,
		decided_operator=$4, decided_at=now(), tax_year=$5 WHERE claim_no=$1`,
		c.No, c.TaxableCents, approver, operator, year); err != nil {
		return c, err
	}
	if err := tx.Commit(ctx); err != nil {
		return c, err
	}
	c.Status, c.DecidedBy, c.DecidedOperator, c.TaxYear = "APPROVED", approver, operator, year
	return c, nil
}

func (s *Store) DenyEAPClaim(ctx context.Context, no, by string, operator int, reason string) error {
	var entered, employee string
	err := s.DB.QueryRow(ctx, `SELECT entered_by, username FROM eap_claims WHERE claim_no=$1`, no).Scan(&entered, &employee)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if strings.EqualFold(by, employee) {
		return ErrSelfApproval
	}
	tag, err := s.DB.Exec(ctx, `UPDATE eap_claims SET status='DENIED', decided_by=$2, decided_operator=$3,
		decided_at=now(), deny_reason=$4 WHERE claim_no=$1 AND status='SUBMITTED'`, no, by, operator, reason)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrClaimDecided
	}
	return err
}

// ExportRow is one line of the payroll export.
type ExportRow struct {
	Batch, ClaimNo, Program, Username, Name string
	OperatorNo, TaxYear                     int
	Total, Taxable                          int64
	ApprovedAt                              time.Time
}

// ExportEAP marks every APPROVED claim EXPORTED under one batch and returns
// them for the payroll file, all in one transaction (nothing is paid twice).
func (s *Store) ExportEAP(ctx context.Context, batch string) ([]ExportRow, error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `UPDATE eap_claims c SET status='EXPORTED', export_batch=$1, exported_at=now()
		FROM users u WHERE u.username=c.username AND c.status='APPROVED'
		RETURNING c.claim_no, c.program, c.username, u.first_name, u.last_name, u.full_name, u.operator_no,
		c.tax_year, c.total_cents, c.taxable_cents, c.decided_at`, batch)
	if err != nil {
		return nil, err
	}
	var out []ExportRow
	for rows.Next() {
		r := ExportRow{Batch: batch}
		var first, last, full string
		if err := rows.Scan(&r.ClaimNo, &r.Program, &r.Username, &first, &last, &full, &r.OperatorNo, &r.TaxYear,
			&r.Total, &r.Taxable, &r.ApprovedAt); err != nil {
			rows.Close()
			return nil, err
		}
		r.Name = strings.TrimSpace(last + ", " + first)
		if first == "" && last == "" {
			r.Name = full
		}
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// oldest approval first, so the file reads in order
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].ApprovedAt.Before(out[j-1].ApprovedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, tx.Commit(ctx)
}

type Cert struct {
	Issuer, Name string
	Active       bool
}

var CertIssuers = []string{"COMPTIA", "CISCO", "MICROSOFT", "ISC2"}

func (s *Store) Certs(ctx context.Context, issuer string, activeOnly bool) ([]Cert, error) {
	rows, err := s.DB.Query(ctx, `SELECT issuer, name, active FROM pdap_certs
		WHERE ($1='' OR issuer=$1) AND (active OR NOT $2) ORDER BY issuer, name`, issuer, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cert
	for rows.Next() {
		var c Cert
		if err := rows.Scan(&c.Issuer, &c.Name, &c.Active); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SetCert(ctx context.Context, issuer, name string, active bool) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO pdap_certs (issuer, name, active) VALUES ($1,$2,$3)
		ON CONFLICT (issuer, name) DO UPDATE SET active=EXCLUDED.active`,
		strings.ToUpper(issuer), strings.ToUpper(name), active)
	return err
}
