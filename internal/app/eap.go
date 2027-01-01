package app

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/receipt"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

// Human Resources: the 2018 Education Accreditation Program (EAP) and
// Professional Development Accreditation Program (PDAP). HR enters the
// turn-in forms; someone else with the EA endorsement approves them;
// `scis eap export` sends approved claims to payroll.

func (s *Session) hrMenu() error {
	items := []term.MenuItem{
		{Text: "EDUCATION ACCREDITATION PROGRAM (EAP)"},
		{Num: 1, Text: "OPEN EAP ACCOUNT", Code: "OPEN"},
		{Num: 2, Text: "VIEW / CLOSE EAP ACCOUNT", Code: "ACCT"},
		{Num: 3, Text: "ENTER EAP TURN-IN FORM", Code: "EAP"},
		{Text: "PROFESSIONAL DEVELOPMENT (PDAP)"},
		{Num: 4, Text: "ENTER PDAP TURN-IN FORM", Code: "PDAP"},
		{Num: 5, Text: "APPROVED CERTIFICATIONS LIST", Code: "CERTS"},
		{Text: "CLAIMS"},
		{Num: 6, Text: "CLAIMS WAITING FOR APPROVAL", Code: "WAIT"},
		{Num: 7, Text: "VIEW AN EMPLOYEE'S CLAIMS", Code: "VIEW"},
	}
	for {
		note := s.user.JobCode + " " + s.user.JobTitle
		if w, err := s.cfg.Store.EAPClaims(s.ctx, "SUBMITTED", ""); err == nil && len(w) > 0 {
			note = fmt.Sprintf("%d CLAIM(S) WAITING FOR APPROVAL", len(w))
		}
		code, err := (&term.Menu{UI: s.ui, Title: "HUMAN RESOURCES MENU", Keys: "F1=HELP  F3=EXIT", Items: items,
			Note: note}).Run()
		if err != nil || code == "" {
			return err
		}
		switch code {
		case "OPEN":
			err = s.openEAPAccount()
		case "ACCT":
			err = s.viewEAPAccounts()
		case "EAP":
			err = s.enterEAPClaim()
		case "PDAP":
			err = s.enterPDAPClaim()
		case "CERTS":
			err = s.certList()
		case "WAIT":
			err = s.claimList("CLAIMS WAITING FOR APPROVAL", "SUBMITTED", "")
		case "VIEW":
			if emp, e := s.findEmployee("VIEW CLAIMS - EMPLOYEE"); e != nil || emp == nil {
				err = e
			} else {
				err = s.claimList("CLAIMS FOR "+emp.Username, "", emp.Username)
			}
		}
		if err != nil {
			return err
		}
	}
}

// findEmployee asks for an active employee's logon ID.
func (s *Session) findEmployee(title string) (*store.User, error) {
	var emp *store.User
	f := &term.Form{UI: s.ui, Title: title, Keys: "F1=HELP  F3=EXIT", NewRecord: true, Fields: []*term.Field{
		{Label: "EMPLOYEE LOGON ID", Width: 12, Required: true, Help: "THE EMPLOYEE'S SCIS LOGON ID, E.G. MATOMC"},
	}}
	f.Validate = func(f *term.Form) *term.Err {
		u, err := s.cfg.Store.User(s.ctx, f.Get("EMPLOYEE LOGON ID"))
		if err != nil || !u.Active {
			return &term.Err{Code: "E01E", Text: "NO ACTIVE EMPLOYEE WITH THAT LOGON ID"}
		}
		emp = &u
		return nil
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return nil, err
	}
	return emp, nil
}

func employeeLine(u store.User) string { return u.OperatorLine() }

var relations = []term.Choice{{Code: "SELF", Text: "THE EMPLOYEE"}, {Code: "SPOUSE", Text: "SPOUSE"},
	{Code: "CHILD", Text: "CHILD"}}

func (s *Session) openEAPAccount() error {
	emp, err := s.findEmployee("OPEN EAP ACCOUNT - EMPLOYEE")
	if err != nil || emp == nil {
		return err
	}
	if a, err := s.cfg.Store.ActiveEAPAccount(s.ctx, emp.Username); err == nil {
		s.ui.Message("E02E", "ALREADY HAS ACTIVE EAP ACCOUNT "+a.No+". CLOSE IT FIRST")
		return nil
	}
	self := strings.ToUpper(strings.TrimSpace(emp.First + " " + emp.Last))
	f := &term.Form{UI: s.ui, Title: "OPEN EAP ACCOUNT", Keys: "F1=HELP  F3=CANCEL  F12=SAVE  ^=BACK", NewRecord: true,
		Fields: []*term.Field{
			{Label: "EMPLOYEE", Value: employeeLine(*emp), ReadOnly: true},
			{Label: "STUDENT IS", Kind: term.KindChoice, Choices: relations, Value: "SELF", Required: true,
				Help: "THE EMPLOYEE, THEIR SPOUSE OR THEIR CHILD"},
			{Label: "STUDENT NAME", Width: 40, Value: self, Required: true},
			{Label: "SCHOOL NAME", Width: 50, Required: true,
				Help: "AN ACCREDITED 2- OR 4-YEAR COLLEGE, UNIVERSITY OR TRADE SCHOOL"},
			{Label: "SCHOOL ADDRESS", Width: 55},
		}}
	f.Extra = func(f *term.Form) {
		t := s.ui.S.Theme()
		s.ui.S.Put(12, 3, "ONE ACTIVE EAP ACCOUNT PER EMPLOYEE. IF THE STUDENT TRANSFERS OR GRADUATES,", t.Label)
		s.ui.S.Put(13, 3, "CLOSE THIS ACCOUNT (VIEW / CLOSE EAP ACCOUNT) AND OPEN A NEW ONE.", t.Label)
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	a := store.EAPAccount{Username: emp.Username, StudentName: f.Get("STUDENT NAME"), Relation: f.Get("STUDENT IS"),
		SchoolName: f.Get("SCHOOL NAME"), SchoolAddress: f.Get("SCHOOL ADDRESS"), OpenedBy: s.user.Username}
	if err := s.cfg.Store.OpenEAPAccount(s.ctx, &a); errors.Is(err, store.ErrEAPActive) {
		s.ui.Message("E02E", "THE EMPLOYEE ALREADY HAS AN ACTIVE EAP ACCOUNT")
		return nil
	} else if err != nil {
		s.fail(err)
		return nil
	}
	s.audit("EAP-OPEN", a.No+" "+a.Username+" "+a.Relation)
	s.ui.Message("E09I", "EAP ACCOUNT "+a.No+" OPENED FOR "+a.Username)
	return nil
}

func (s *Session) viewEAPAccounts() error {
	emp, err := s.findEmployee("EAP ACCOUNTS - EMPLOYEE")
	if err != nil || emp == nil {
		return err
	}
	for {
		accts, err := s.cfg.Store.EAPAccounts(s.ctx, emp.Username)
		if err != nil {
			s.fail(err)
			return nil
		}
		if len(accts) == 0 {
			s.ui.Message("E03E", emp.Username+" HAS NO EAP ACCOUNTS")
			return nil
		}
		rows := make([]string, len(accts))
		for i, a := range accts {
			rows[i] = fmt.Sprintf("%-12s %-8s %-6s %-20s %-22s", a.No, a.Status, a.Relation, trunc(a.StudentName, 20),
				trunc(a.SchoolName, 22))
		}
		i, err := s.listPick("EAP ACCOUNTS "+emp.Username, fmt.Sprintf("%-12s %-8s %-6s %-20s %-22s", "ACCOUNT",
			"STATUS", "WHO", "STUDENT", "SCHOOL"), rows, "")
		if err != nil || i < 0 {
			return err
		}
		if err := s.showEAPAccount(*emp, accts[i]); err != nil {
			return err
		}
	}
}

var closeReasons = []term.Choice{{Code: "GRADUATED", Text: "GRADUATED"}, {Code: "TRANSFERRED", Text: "CHANGED SCHOOLS"},
	{Code: "NOT ENROLLED", Text: "NO LONGER ENROLLED"}, {Code: "LEFT COMPANY", Text: "EMPLOYEE LEFT"},
	{Code: "OTHER", Text: "OTHER"}}

func (s *Session) showEAPAccount(emp store.User, a store.EAPAccount) error {
	keys := "F3=EXIT"
	if a.Status == "ACTIVE" {
		keys = "F3=EXIT  F10=CLOSE ACCOUNT"
	}
	f := &term.Form{UI: s.ui, Title: "EAP ACCOUNT " + a.No, Keys: keys, Fields: []*term.Field{
		{Label: "EMPLOYEE", Value: employeeLine(emp), ReadOnly: true},
		{Label: "STUDENT", Value: a.StudentName + " (" + a.Relation + ")", ReadOnly: true},
		{Label: "SCHOOL", Value: a.SchoolName, ReadOnly: true},
		{Label: "SCHOOL ADDRESS", Value: a.SchoolAddress, ReadOnly: true},
		{Label: "STATUS", Value: strings.TrimSpace(a.Status + " " + a.InactiveReason), ReadOnly: true},
		{Label: "OPENED", Value: s.local(a.OpenedAt).Format("01/02/2006"), ReadOnly: true},
	}}
	f.OnKey = func(f *term.Form, k term.Key) (bool, error) { return k.Is(term.KeyF10) && a.Status == "ACTIVE", nil }
	res, _, err := f.Run()
	if err != nil || res != term.Custom {
		return err
	}
	why, k, err := s.ui.DropDown(10, 20, "WHY CLOSE?", closeReasons, "GRADUATED")
	if err != nil || k.Is(term.KeyF3) || why == "" {
		return err
	}
	ok, err := s.ui.Confirm("CLOSE " + a.No + " (" + why + ")?")
	if err != nil || !ok {
		return err
	}
	if err := s.cfg.Store.CloseEAPAccount(s.ctx, a.No, why, s.user.Username); err != nil {
		s.fail(err)
		return nil
	}
	s.audit("EAP-CLOSE", a.No+" "+why)
	s.ui.Message("E09I", "EAP ACCOUNT "+a.No+" IS NOW INACTIVE")
	return nil
}

var (
	semesters   = []term.Choice{{Code: "FALL", Text: "FALL"}, {Code: "SPRING", Text: "SPRING"}, {Code: "SUMMER", Text: "SUMMER"}}
	enrollments = []term.Choice{{Code: "FULL-TIME", Text: "AS SET BY THE SCHOOL"}, {Code: "PART-TIME", Text: "AS SET BY THE SCHOOL"}}
	yesNo       = []term.Choice{{Code: "Y", Text: "YES"}, {Code: "N", Text: "NO"}}
	schoolYrRe  = regexp.MustCompile(`^(\d{4})-(\d{4})$`)
)

func (s *Session) enterEAPClaim() error {
	emp, err := s.findEmployee("EAP TURN-IN FORM - EMPLOYEE")
	if err != nil || emp == nil {
		return err
	}
	acct, err := s.cfg.Store.ActiveEAPAccount(s.ctx, emp.Username)
	if err != nil {
		s.ui.Message("E03E", emp.Username+" HAS NO ACTIVE EAP ACCOUNT. OPEN ONE FIRST")
		return nil
	}
	f := &term.Form{UI: s.ui, Title: "EAP TURN-IN FORM", Keys: "F1=HELP  F3=CANCEL  F12=NEXT  ^=BACK", NewRecord: true,
		Fields: []*term.Field{
			{Label: "EMPLOYEE", Value: employeeLine(*emp), ReadOnly: true},
			{Label: "EAP ACCOUNT", Value: acct.No, ReadOnly: true},
			{Label: "STUDENT", Value: acct.StudentName + " (" + acct.Relation + ")", ReadOnly: true},
			{Label: "SCHOOL", Value: acct.SchoolName, ReadOnly: true},
			{Label: "SEMESTER", Kind: term.KindChoice, Choices: semesters, Required: true},
			{Label: "SCHOOL YEAR", Width: 9, Value: store.SchoolYear(s.today()), Required: true,
				Help: "E.G. 2026-2027"},
			{Label: "SCHOOL STATUS", Kind: term.KindChoice, Choices: enrollments, Required: true,
				Help: "FULL-TIME OR PART-TIME AS THE SCHOOL COUNTS IT"},
			{Label: "GOOD STANDING", Kind: term.KindChoice, Choices: yesNo, Required: true,
				Help: "THE STUDENT MUST BE IN GOOD ACADEMIC STANDING WITH THE SCHOOL"},
			{Label: "TRANSCRIPT RECVD", Kind: term.KindChoice, Choices: yesNo, Required: true,
				Help: "THE SCHOOL'S TRANSCRIPT FOR THIS SEMESTER (ONE PER SEMESTER)"},
			{Label: "BOOKS COST", Width: 10, Kind: term.KindMoney, Value: "0.00",
				Help: "TOTAL ON THE BOOK RECEIPTS/INVOICES TURNED IN"},
		}}
	f.Validate = func(f *term.Form) *term.Err {
		m := schoolYrRe.FindStringSubmatch(f.Get("SCHOOL YEAR"))
		if m == nil || atoi(m[2]) != atoi(m[1])+1 {
			return &term.Err{Code: "E10E", Text: "SCHOOL YEAR IS TWO YEARS IN A ROW, E.G. 2026-2027"}
		}
		if f.Get("GOOD STANDING") != "Y" {
			return &term.Err{Code: "E05E", Text: "NOT ELIGIBLE: THE STUDENT MUST BE IN GOOD ACADEMIC STANDING"}
		}
		if f.Get("TRANSCRIPT RECVD") != "Y" {
			return &term.Err{Code: "E05E", Text: "THE SCHOOL'S TRANSCRIPT IS NEEDED BEFORE THE CLAIM IS ENTERED"}
		}
		if _, err := term.ParseMoney(or(strings.ReplaceAll(f.Get("BOOKS COST"), ",", ""), "0")); err != nil {
			return &term.Err{Code: "V02E", Text: "BOOKS COST IS AN AMOUNT, E.G. 289.50"}
		}
		return nil
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	books, _ := term.ParseMoney(or(strings.ReplaceAll(f.Get("BOOKS COST"), ",", ""), "0"))
	c := store.EAPClaim{Program: "EAP", Username: emp.Username, AccountNo: acct.No, Relation: acct.Relation,
		Semester: f.Get("SEMESTER"), SchoolYear: f.Get("SCHOOL YEAR"), Enrollment: f.Get("SCHOOL STATUS"),
		BooksCents: books, EnteredBy: s.user.Username, EnteredOperator: s.user.OperatorNo, Employee: *emp, Account: acct}
	plan, err := s.cfg.Store.EAPPlan(s.ctx)
	if err != nil {
		s.fail(err)
		return nil
	}
	ok, err := s.classGrid(plan, &c)
	if err != nil || !ok {
		return err
	}
	return s.submitClaim(&c)
}

const maxClasses = 10
const gridFmt = "%-24s %-10s %2s %9s %1s %10s"

// classGrid is the class table from the turn-in form: class, subject and
// number, credit hours, price per hour, grade. ENTER adds a class, F8
// changes one, F9 removes one, F12 submits.
func (s *Session) classGrid(plan store.EAPPlan, c *store.EAPClaim) (bool, error) {
	u := s.ui
	for {
		store.ComputeEAP(plan, c)
		u.Begin("EAP CLASSES "+c.Semester+" "+c.SchoolYear, "F3=CANCEL  F8=CHANGE  F9=REMOVE  F12=SUBMIT")
		t := u.S.Theme()
		u.S.Put(4, 1, fmt.Sprintf("%-3s "+gridFmt, "#", "CLASS NAME", "SUBJECT/NO", "CR", "PRICE/HR", "G", "REFUND"), t.Title)
		credits := 0
		for i, cl := range c.Classes {
			credits += cl.Credits
			u.S.Put(5+i, 1, fmt.Sprintf("%2d. "+gridFmt, i+1, trunc(cl.Name, 24), trunc(cl.Subject, 10), fmt.Sprint(cl.Credits),
				term.Money(cl.PriceCents), cl.Grade, term.Money(cl.AwardCents)), t.Value)
		}
		if len(c.Classes) == 0 {
			u.S.Put(5, 5, "NO CLASSES YET. PRESS ENTER TO ADD THE FIRST CLASS FROM THE TRANSCRIPT.", t.Label)
		}
		gpa := fmt.Sprintf("%d.%02d", c.GPA/100, c.GPA%100)
		right := func(row int, label string, v int64) {
			u.S.Put(row, 44, fmt.Sprintf("%-24s %12s", label, term.Money(v)), t.Label)
		}
		u.S.Put(16, 1, fmt.Sprintf("%s  %d CREDITS  GPA %s", c.Enrollment, credits, gpa), t.Label)
		right(16, "TUITION BY GRADE", c.TuitionAward)
		right(17, "GPA "+gpa+" BONUS", c.GPABonus)
		right(18, "BOOKS "+term.Money(c.BooksCents), c.BooksAward)
		u.S.Put(19, 44, fmt.Sprintf("%-24s %12s", "TOTAL", term.Money(c.TotalCents)), t.Title)
		v, k, err := u.Prompt("ENTER=ADD CLASS, OR LINE # AND F8/F9:", 2, term.KindDigits)
		if err != nil {
			return false, err
		}
		switch {
		case k.Is(term.KeyF3):
			ok, err := u.Confirm("MD02W LEAVE WITHOUT SAVING?")
			if err != nil || ok {
				return false, err
			}
		case k.Is(term.KeyF12):
			if len(c.Classes) == 0 {
				u.Message("E06E", "ENTER AT LEAST ONE CLASS FROM THE TRANSCRIPT")
				continue
			}
			return true, nil
		case k.Is(term.KeyF8) || k.Is(term.KeyF9):
			n, _ := strconv.Atoi(v)
			if n < 1 || n > len(c.Classes) {
				u.Message("F01E", "TYPE THE CLASS LINE NUMBER, THEN F8 OR F9")
				continue
			}
			if k.Is(term.KeyF9) {
				c.Classes = append(c.Classes[:n-1], c.Classes[n:]...)
				continue
			}
			cl, ok, err := s.classForm(c.Classes[n-1], "CHANGE CLASS")
			if err != nil {
				return false, err
			}
			if ok {
				c.Classes[n-1] = cl
			}
		case k.Is(term.KeyEnter) && v == "":
			if len(c.Classes) >= maxClasses {
				u.Message("E06E", fmt.Sprintf("UP TO %d CLASSES ON ONE FORM", maxClasses))
				continue
			}
			cl, ok, err := s.classForm(store.EAPClass{}, "ADD CLASS")
			if err != nil {
				return false, err
			}
			if ok {
				c.Classes = append(c.Classes, cl)
			}
		}
	}
}

var gradeChoices = []term.Choice{{Code: "A", Text: "4.0"}, {Code: "B", Text: "3.0"}, {Code: "C", Text: "2.0"},
	{Code: "D", Text: "1.0"}, {Code: "F", Text: "0.0"}}

func (s *Session) classForm(cl store.EAPClass, title string) (store.EAPClass, bool, error) {
	price := ""
	if cl.PriceCents > 0 {
		price = term.Money(cl.PriceCents)
	}
	credits := ""
	if cl.Credits > 0 {
		credits = fmt.Sprint(cl.Credits)
	}
	f := &term.Form{UI: s.ui, Title: title, Keys: "F1=HELP  F3=CANCEL  F12=OK  ^=BACK", NewRecord: cl.Name == "",
		Fields: []*term.Field{
			{Label: "CLASS NAME", Width: 30, Value: cl.Name, Required: true, Help: "E.G. EFF PUBLIC SPEAKING"},
			{Label: "SUBJECT/NUMBER", Width: 10, Value: cl.Subject, Help: "E.G. COMM 1000"},
			{Label: "CREDIT HOURS", Width: 2, Kind: term.KindDigits, Value: credits, Required: true},
			{Label: "PRICE PER HOUR", Width: 9, Kind: term.KindMoney, Value: price, Required: true,
				Help: "TUITION PER CREDIT HOUR ONLY. LAB, SUPPORT AND OTHER FEES ARE NOT PAID"},
			{Label: "GRADE", Kind: term.KindChoice, Choices: gradeChoices, Value: cl.Grade, Required: true,
				Help: "LETTER GRADE ON THE TRANSCRIPT (4.0 SCALE)"},
		}}
	f.Validate = func(f *term.Form) *term.Err {
		if n := atoi(f.Get("CREDIT HOURS")); n < 1 || n > 12 {
			return &term.Err{Code: "E06E", Text: "CREDIT HOURS ARE 1 TO 12"}
		}
		if _, err := term.ParseMoney(strings.ReplaceAll(f.Get("PRICE PER HOUR"), ",", "")); err != nil {
			return &term.Err{Code: "V02E", Text: "PRICE PER HOUR IS AN AMOUNT, E.G. 100.00"}
		}
		return nil
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return cl, false, err
	}
	p, _ := term.ParseMoney(strings.ReplaceAll(f.Get("PRICE PER HOUR"), ",", ""))
	return store.EAPClass{Name: f.Get("CLASS NAME"), Subject: f.Get("SUBJECT/NUMBER"), Credits: atoi(f.Get("CREDIT HOURS")),
		PriceCents: p, Grade: f.Get("GRADE")}, true, nil
}

// submitClaim saves the claim as SUBMITTED and prints the summary.
func (s *Session) submitClaim(c *store.EAPClaim) error {
	ok, err := s.ui.Confirm(fmt.Sprintf("SUBMIT %s CLAIM FOR %s?", c.Program, term.Money(c.TotalCents)))
	if err != nil || !ok {
		return err
	}
	switch err := s.cfg.Store.SubmitEAPClaim(s.ctx, c); {
	case errors.Is(err, store.ErrEAPSemester):
		s.ui.Message("E04E", "A TRANSCRIPT FOR "+c.Semester+" "+c.SchoolYear+" IS ALREADY IN (ONE PER SEMESTER)")
		return nil
	case errors.Is(err, store.ErrNoActiveEAP):
		s.ui.Message("E03E", "THE EAP ACCOUNT IS NO LONGER ACTIVE")
		return nil
	case err != nil:
		s.fail(err)
		return nil
	}
	s.audit("EAP-SUBMIT", fmt.Sprintf("%s %s %s", c.No, c.Username, term.Money(c.TotalCents)))
	where := s.printClaim(c.No)
	s.ui.Message("E09I", trunc(c.No+" SUBMITTED FOR APPROVAL. "+where, 72))
	return nil
}

var certIssuerChoices = []term.Choice{{Code: "COMPTIA", Text: "COMPTIA"}, {Code: "CISCO", Text: "CISCO"},
	{Code: "MICROSOFT", Text: "MICROSOFT"}, {Code: "ISC2", Text: "(ISC)2"}}
var certActivities = []term.Choice{{Code: "COMPLETED", Text: "NEW CERTIFICATION"},
	{Code: "RENEWAL", Text: "RENEWED CERTIFICATION"}}

func (s *Session) certChoices(issuer string) []term.Choice {
	certs, _ := s.cfg.Store.Certs(s.ctx, issuer, true)
	out := make([]term.Choice, len(certs))
	for i, c := range certs {
		out[i] = term.Choice{Code: c.Name}
	}
	return out
}

func (s *Session) enterPDAPClaim() error {
	emp, err := s.findEmployee("PDAP TURN-IN FORM - EMPLOYEE")
	if err != nil || emp == nil {
		return err
	}
	certField := &term.Field{Label: "CERTIFICATION", Kind: term.KindChoice, Choices: s.certChoices("COMPTIA"),
		Required: true, Help: "ONLY CERTIFICATIONS ON THE APPROVED LIST ARE PAID"}
	f := &term.Form{UI: s.ui, Title: "PDAP TURN-IN FORM", Keys: "F1=HELP  F3=CANCEL  F12=SUBMIT  ^=BACK", NewRecord: true,
		Fields: []*term.Field{
			{Label: "EMPLOYEE", Value: employeeLine(*emp), ReadOnly: true},
			{Label: "ISSUER", Kind: term.KindChoice, Choices: certIssuerChoices, Value: "COMPTIA", Required: true,
				Check: func(v string) *term.Err {
					certField.Choices = s.certChoices(v)
					keep := false
					for _, c := range certField.Choices {
						keep = keep || c.Code == certField.Value
					}
					if !keep {
						certField.Value = ""
					}
					return nil
				}},
			certField,
			{Label: "ACTIVITY", Kind: term.KindChoice, Choices: certActivities, Value: "COMPLETED", Required: true},
			{Label: "LICENSE NUMBER", Width: 30, Required: true, Help: "THE CERTIFICATION OR LICENSE NUMBER ON THE COPY"},
			{Label: "DATE PASSED", Width: 8, Kind: term.KindDate, Required: true, Help: "MM/DD/YY"},
			{Label: "EXAM/RENEWAL FEE", Width: 9, Kind: term.KindMoney, Required: true,
				Help: "THE EXAM OR RENEWAL FEE ONLY. BOOKS AND STUDY MATERIALS ARE NOT PAID"},
			{Label: "CERT COPY RECVD", Kind: term.KindChoice, Choices: yesNo, Required: true},
			{Label: "RECEIPT RECVD", Kind: term.KindChoice, Choices: yesNo, Required: true},
		}}
	f.Validate = func(f *term.Form) *term.Err {
		d := parseDateField(f.Get("DATE PASSED"))
		if d.IsZero() || d.After(s.today()) {
			return &term.Err{Code: "V03E", Text: "DATE PASSED IS MM/DD/YY AND NOT IN THE FUTURE"}
		}
		fee, err := term.ParseMoney(strings.ReplaceAll(f.Get("EXAM/RENEWAL FEE"), ",", ""))
		if err != nil || fee <= 0 {
			return &term.Err{Code: "E11E", Text: "THE EXAM OR RENEWAL FEE IS NEEDED, E.G. 392.00"}
		}
		if f.Get("CERT COPY RECVD") != "Y" || f.Get("RECEIPT RECVD") != "Y" {
			return &term.Err{Code: "E05E", Text: "A COPY OF THE CERTIFICATION AND THE RECEIPT ARE BOTH NEEDED"}
		}
		ok := false
		for _, c := range s.certChoices(f.Get("ISSUER")) {
			ok = ok || c.Code == f.Get("CERTIFICATION")
		}
		if !ok {
			return &term.Err{Code: "E11E", Text: "THAT CERTIFICATION IS NOT ON THE APPROVED LIST"}
		}
		return nil
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	fee, _ := term.ParseMoney(strings.ReplaceAll(f.Get("EXAM/RENEWAL FEE"), ",", ""))
	c := store.EAPClaim{Program: "PDAP", Username: emp.Username, Relation: "SELF", CertIssuer: f.Get("ISSUER"),
		CertName: f.Get("CERTIFICATION"), CertActivity: f.Get("ACTIVITY"), LicenseNo: f.Get("LICENSE NUMBER"),
		PassedOn: parseDateField(f.Get("DATE PASSED")), FeeCents: fee, TotalCents: fee,
		EnteredBy: s.user.Username, EnteredOperator: s.user.OperatorNo}
	return s.submitClaim(&c)
}

func (s *Session) certList() error {
	certs, err := s.cfg.Store.Certs(s.ctx, "", true)
	if err != nil {
		s.fail(err)
		return nil
	}
	lines := make([]string, len(certs))
	for i, c := range certs {
		lines[i] = fmt.Sprintf("%-10s %s", c.Issuer, c.Name)
	}
	return s.pager("APPROVED CERTIFICATIONS", fmt.Sprintf("%-10s %s", "ISSUER", "CERTIFICATION"), lines)
}

// pager shows lines 14 at a time: F7 back, F8 forward, F3 exit.
func (s *Session) pager(title, header string, lines []string) error {
	const per = 14
	top := 0
	for {
		s.ui.Begin(title, "F3=EXIT  F7=BACK  F8=FORWARD")
		t := s.ui.S.Theme()
		s.ui.S.Put(4, 3, header, t.Title)
		for i := 0; i < per && top+i < len(lines); i++ {
			s.ui.S.Put(5+i, 3, trunc(lines[top+i], 76), t.Value)
		}
		s.ui.S.Put(20, 3, fmt.Sprintf("LINES %d-%d OF %d", top+1, min(top+per, len(lines)), len(lines)), t.Label)
		k, err := s.ui.Pause("F7/F8 TO PAGE, F3 TO EXIT")
		if err != nil {
			return err
		}
		switch {
		case k.Is(term.KeyF3):
			return nil
		case k.Is(term.KeyF8) && top+per < len(lines):
			top += per
		case k.Is(term.KeyF7) && top > 0:
			top -= per
		}
	}
}

func claimWhat(c store.EAPClaim) string {
	if c.Program == "PDAP" {
		return c.CertIssuer + " " + c.CertName
	}
	return c.Semester + " " + c.SchoolYear + " " + c.Relation
}

func (s *Session) claimList(title, status, username string) error {
	for {
		claims, err := s.cfg.Store.EAPClaims(s.ctx, status, username)
		if err != nil {
			s.fail(err)
			return nil
		}
		if len(claims) == 0 {
			s.ui.Message("E12W", "NO CLAIMS TO SHOW")
			return nil
		}
		if len(claims) > 15 {
			claims = claims[:15] // newest 15
		}
		hdr := fmt.Sprintf("%-14s %-8s %-9s %-24s %11s", "CLAIM", "LOGON", "STATUS", "FOR", "AMOUNT")
		rows := make([]string, len(claims))
		for i, c := range claims {
			rows[i] = fmt.Sprintf("%-14s %-8s %-9s %-24s %11s", c.No, trunc(c.Username, 8), c.Status,
				trunc(claimWhat(c), 24), term.Money(c.TotalCents))
		}
		i, err := s.listPick(title, hdr, rows, "")
		if err != nil || i < 0 {
			return err
		}
		if err := s.viewClaim(claims[i].No); err != nil {
			return err
		}
	}
}

// viewClaim shows a claim; F6 prints it, and while it waits for approval
// F10 approves and F11 denies (EA endorsement or a 2-key turn; never the
// employee or whoever entered it).
func (s *Session) viewClaim(no string) error {
	for {
		c, err := s.cfg.Store.EAPClaim(s.ctx, no)
		if err != nil {
			s.ui.Message("E08E", "CLAIM NOT FOUND")
			return nil
		}
		keys := "F3=EXIT  F6=PRINT"
		if c.Status == "SUBMITTED" {
			keys += "  F10=APPROVE  F11=DENY"
		}
		fields := []*term.Field{
			{Label: "EMPLOYEE", Value: employeeLine(c.Employee), ReadOnly: true},
			{Label: "STATUS", Value: c.Status, ReadOnly: true},
		}
		if c.Program == "EAP" {
			credits := 0
			for _, cl := range c.Classes {
				credits += cl.Credits
			}
			fields = append(fields,
				&term.Field{Label: "STUDENT", Value: c.Account.StudentName + " (" + c.Relation + ")", ReadOnly: true},
				&term.Field{Label: "SCHOOL", Value: c.Account.SchoolName, ReadOnly: true},
				&term.Field{Label: "SEMESTER", Value: c.Semester + " " + c.SchoolYear + "  " + c.Enrollment, ReadOnly: true},
				&term.Field{Label: "CLASSES", Value: fmt.Sprintf("%d CLASSES, %d CREDITS, GPA %d.%02d", len(c.Classes),
					credits, c.GPA/100, c.GPA%100), ReadOnly: true},
				&term.Field{Label: "TUITION BY GRADE", Value: term.Money(c.TuitionAward) + " OF " + term.Money(c.TuitionCents), ReadOnly: true},
				&term.Field{Label: "GPA BONUS", Value: term.Money(c.GPABonus), ReadOnly: true},
				&term.Field{Label: "BOOKS", Value: term.Money(c.BooksAward) + " OF " + term.Money(c.BooksCents), ReadOnly: true},
			)
		} else {
			fields = append(fields,
				&term.Field{Label: "CERTIFICATION", Value: c.CertIssuer + " " + c.CertName, ReadOnly: true},
				&term.Field{Label: "ACTIVITY", Value: c.CertActivity + "  PASSED " + c.PassedOn.Format("01/02/2006"), ReadOnly: true},
				&term.Field{Label: "LICENSE NUMBER", Value: c.LicenseNo, ReadOnly: true},
				&term.Field{Label: "EXAM/RENEWAL FEE", Value: term.Money(c.FeeCents), ReadOnly: true},
			)
		}
		fields = append(fields, &term.Field{Label: "TOTAL", Value: term.Money(c.TotalCents), ReadOnly: true})
		switch c.Status {
		case "APPROVED", "EXPORTED":
			fields = append(fields, &term.Field{Label: "TAXABLE PART", Value: fmt.Sprintf("%s (TAX YEAR %d)",
				term.Money(c.TaxableCents), c.TaxYear), ReadOnly: true})
		case "DENIED":
			fields = append(fields, &term.Field{Label: "DENIED BECAUSE", Value: c.DenyReason, ReadOnly: true})
		}
		f := &term.Form{UI: s.ui, Title: c.Program + " CLAIM " + c.No, Keys: keys, Fields: fields}
		f.OnKey = func(f *term.Form, k term.Key) (bool, error) {
			return k.Is(term.KeyF6) || (c.Status == "SUBMITTED" && (k.Is(term.KeyF10) || k.Is(term.KeyF11))), nil
		}
		res, k, err := f.Run()
		if err != nil || res != term.Custom {
			return err
		}
		switch {
		case k.Is(term.KeyF6):
			s.ui.Message("MD04I", trunc(s.printClaim(c.No), 72))
		case k.Is(term.KeyF10):
			if err := s.decideClaim(c, true); err != nil {
				return err
			}
		case k.Is(term.KeyF11):
			if err := s.decideClaim(c, false); err != nil {
				return err
			}
		}
	}
}

// approver: the signed-on user if they have EA and aren't the employee or
// the person who entered the claim; otherwise a 2-key turn by someone who is.
func (s *Session) approver(c store.EAPClaim, why string) (store.User, bool, error) {
	conflicted := strings.EqualFold(s.user.Username, c.Username) || strings.EqualFold(s.user.Username, c.EnteredBy)
	if s.user.Endorsed("EA") && !conflicted {
		s.audit("ENDORSED", s.user.Username+" EA "+why)
		return s.user, true, nil
	}
	if conflicted {
		s.ui.Message("E07E", "YOU ENTERED THIS CLAIM OR ARE BEING PAID BY IT. ANOTHER APPROVER IS NEEDED")
	}
	name, err := s.twoKeyTurn("EA", why)
	if err != nil || name == "" {
		return store.User{}, false, err
	}
	if strings.EqualFold(name, c.Username) || strings.EqualFold(name, c.EnteredBy) {
		s.ui.Message("E07E", "THE APPROVER CAN'T BE THE EMPLOYEE OR THE PERSON WHO ENTERED IT")
		return store.User{}, false, nil
	}
	u, err := s.cfg.Store.User(s.ctx, name)
	return u, err == nil, err
}

func (s *Session) decideClaim(c store.EAPClaim, approve bool) error {
	verb := "DENY"
	if approve {
		verb = "APPROVE"
	}
	reason := ""
	if !approve {
		v, k, err := s.ui.Prompt("WHY DENIED?", 50, term.KindUpper)
		if err != nil || k.Is(term.KeyF3) {
			return err
		}
		if v == "" {
			s.ui.Message("V01E", "A REASON IS NEEDED TO DENY A CLAIM")
			return nil
		}
		reason = v
	}
	appr, ok, err := s.approver(c, verb+" "+c.No)
	if err != nil || !ok {
		return err
	}
	if approve {
		done, err := s.cfg.Store.ApproveEAPClaim(s.ctx, c.No, appr.Username, appr.OperatorNo, s.today().Year())
		switch {
		case errors.Is(err, store.ErrSelfApproval):
			s.ui.Message("E07E", "THE APPROVER CAN'T BE THE EMPLOYEE OR THE PERSON WHO ENTERED IT")
			return nil
		case errors.Is(err, store.ErrClaimDecided):
			s.ui.Message("E08E", "THIS CLAIM IS NO LONGER WAITING FOR APPROVAL")
			return nil
		case err != nil:
			s.fail(err)
			return nil
		}
		s.audit("EAP-APPROVE", fmt.Sprintf("%s by %s taxable %s", c.No, appr.Username, term.Money(done.TaxableCents)))
		s.ui.Message("E09I", fmt.Sprintf("%s APPROVED. %s TAXABLE. GOES OUT IN THE NEXT PAYROLL EXPORT", c.No,
			term.Money(done.TaxableCents)))
		return nil
	}
	switch err := s.cfg.Store.DenyEAPClaim(s.ctx, c.No, appr.Username, appr.OperatorNo, reason); {
	case errors.Is(err, store.ErrClaimDecided):
		s.ui.Message("E08E", "THIS CLAIM IS NO LONGER WAITING FOR APPROVAL")
		return nil
	case errors.Is(err, store.ErrSelfApproval):
		s.ui.Message("E07E", "THE APPROVER CAN'T BE THE EMPLOYEE")
		return nil
	case err != nil:
		s.fail(err)
		return nil
	}
	s.audit("EAP-DENY", c.No+" by "+appr.Username+": "+reason)
	s.ui.Message("E09I", c.No+" DENIED")
	return nil
}

// printClaim spools the claim summary and says where it went.
func (s *Session) printClaim(no string) string {
	c, err := s.cfg.Store.EAPClaim(s.ctx, no)
	if err != nil {
		return "NOT PRINTED: CLAIM NOT FOUND"
	}
	plan, _ := s.cfg.Store.EAPPlan(s.ctx)
	mgr, _ := s.cfg.Store.ManagerName(s.ctx, s.loc)
	pages := receipt.ClaimSummary(receipt.ClaimDoc{Company: s.cfg.Company, Location: s.loc, Manager: mgr, Claim: c,
		Plan: plan, Operator: s.user.OperatorNo, Env: s.env, When: time.Now().In(s.loc.Zone())})
	where, err := s.spool(c.No, pages)
	if err != nil {
		s.fail(err)
		return "NOT PRINTED"
	}
	s.audit("EAP-PRINT", c.No)
	return "PRINTED TO " + where
}
