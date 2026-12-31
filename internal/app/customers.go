package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

var states = func() []term.Choice {
	codes := strings.Fields(`OH AL AK AZ AR CA CO CT DE DC FL GA HI ID IL IN IA KS KY LA ME MD MA MI MN MS MO MT NE NV NH NJ NM NY NC ND OK OR PA RI SC SD TN TX UT VT VA WA WV WI WY`)
	out := make([]term.Choice, len(codes))
	for i, c := range codes {
		out[i] = term.Choice{Code: c}
	}
	return out
}()

// Flags from the 2018 Functions Document. The ones that stop a sale or need
// a manager blink red on the customer screen.
var flagText = map[string]string{
	"AO": "ACCOUNT OVERRIDE REQUIRED", "AP": "AUTHORIZED PRIMARY USER", "BC": "BAD CHECK",
	"CC": "CREDIT CARD ON FILE EXPIRED", "DA": "DELINQUENT ACCOUNT", "DC": "DEBIT CARD ON FILE EXPIRED",
	"DU": "DELETED USER ACCOUNT", "FF": "FILE RECORD FULL", "FW": "FILE RECORD FULL WARNING",
	"GS": "GENERAL SLA", "IO": "INVOICE ONLY", "MI": "MISSING INFORMATION", "MM": "PAYMENT METHOD MISSING",
	"NP": "NON-PAYMENT", "NS": "NO SLA ON FILE", "PA": "PORTED ACCOUNT", "PR": "PROMOTIONS ACTIVE",
	"RU": "RESTRICTED USER ACCOUNT", "SE": "SLA EXPIRED",
}

var alarmFlags = map[string]bool{"AO": true, "BC": true, "DA": true, "NP": true, "RU": true, "DU": true}

func checkZip(v string) *term.Err {
	if len(v) != 5 {
		return term.E("V05E", "ZIP CODE MUST BE 5 DIGITS")
	}
	return nil
}

func checkEmail(v string) *term.Err {
	at := strings.Index(v, "@")
	if at < 1 || !strings.Contains(v[at:], ".") || strings.ContainsAny(v, " ,;") {
		return term.E("V06E", "E-MAIL ADDRESS LOOKS WRONG")
	}
	return nil
}

func customerFields(c *store.Customer, isNew bool, zone *time.Location) []*term.Field {
	isB := func(f *term.Form) bool { return f.Get("ACCOUNT TYPE") != "B" }
	fs := []*term.Field{}
	if !isNew {
		fs = append(fs,
			&term.Field{Label: "ACCOUNT NUMBER", Value: c.Account, ReadOnly: true},
			&term.Field{Label: "DATE CREATED", Value: c.CreatedAt.In(zone).Format("01/02/06"), ReadOnly: true},
		)
	}
	fs = append(fs,
		&term.Field{Label: "ACCOUNT TYPE", Kind: term.KindChoice, Required: true, ReadOnly: !isNew, Value: c.Kind,
			Choices: []term.Choice{{Code: "C", Text: "CONSUMER"}, {Code: "B", Text: "BUSINESS"}}},
		&term.Field{Label: "BUSINESS NAME", Width: 40, Required: true, Value: c.Business, Hidden: isB},
		&term.Field{Label: "FIRST NAME", Width: 20, Required: true, Value: c.FirstName},
		&term.Field{Label: "LAST NAME", Width: 25, Required: true, Value: c.LastName},
		&term.Field{Label: "ADDRESS", Width: 40, Value: c.Address1},
		&term.Field{Label: "ADDRESS LINE 2", Width: 40, Value: c.Address2},
		&term.Field{Label: "CITY", Width: 25, Value: c.City},
		&term.Field{Label: "STATE", Kind: term.KindChoice, Choices: states, Value: or(c.State, "OH")},
		&term.Field{Label: "ZIP CODE", Width: 5, Kind: term.KindDigits, Value: c.Zip, Check: checkZip},
		&term.Field{Label: "PHONE NUMBER", Width: 10, Kind: term.KindPhone, Required: true, Value: c.Phone},
		&term.Field{Label: "E-MAIL ADDRESS", Width: 50, Kind: term.KindText, Value: c.Email, Check: checkEmail},
	)
	if c.Kind == "B" && !isNew {
		fs[4].Label = "PRIMARY FIRST NAME"
		fs[5].Label = "PRIMARY LAST NAME"
	}
	return fs
}

func fillCustomer(f *term.Form, c *store.Customer) {
	if v := f.Get("ACCOUNT TYPE"); v != "" {
		c.Kind = v
	}
	c.Business = ""
	if c.Kind == "B" {
		c.Business = f.Get("BUSINESS NAME")
	}
	get := func(a, b string) string {
		if fl := f.Field(a); fl != nil {
			return fl.Value
		}
		return f.Get(b)
	}
	c.FirstName = get("FIRST NAME", "PRIMARY FIRST NAME")
	c.LastName = get("LAST NAME", "PRIMARY LAST NAME")
	c.Address1 = f.Get("ADDRESS")
	c.Address2 = f.Get("ADDRESS LINE 2")
	c.City = f.Get("CITY")
	c.State = f.Get("STATE")
	c.Zip = f.Get("ZIP CODE")
	c.Phone = f.Get("PHONE NUMBER")
	c.Email = strings.ToLower(f.Get("E-MAIL ADDRESS"))
}

// createCustomer is the NEW CONSUMER/BUSINESS ACCOUNT window.
func (s *Session) createCustomer() (*store.Customer, error) {
	c := &store.Customer{Kind: "", State: "OH", City: strings.ToUpper(s.loc.City)}
	f := &term.Form{UI: s.ui, Title: "CREATE CUSTOMER ACCOUNT", Keys: "F1=HELP  F3=EXIT  F12=SAVE  ^=BACK",
		Fields: customerFields(c, true, s.loc.Zone()), NewRecord: true}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return nil, err
	}
	fillCustomer(f, c)
	c.Location = s.loc.Code
	c.CreatedBy = s.user.Username
	if c.Email == "" || c.Address1 == "" {
		c.Flags = append(c.Flags, "MI")
	}
	if err := s.cfg.Store.CreateCustomer(s.ctx, c); err != nil {
		s.fail(err)
		return nil, nil
	}
	s.audit("CUST-NEW", c.Account)
	s.ui.Message("MD04I", "ACCOUNT "+c.Account+" CREATED")
	return c, s.viewCustomer(c.Account)
}

// pickCustomer asks for a search and returns the chosen account, or nil.
func (s *Session) pickCustomer(title string) (*store.Customer, error) {
	return s.pickCustomerOpts(title, false)
}

// pickCustomerOpts: with generic set (sales only), 42 and 52 find the
// generic Stratford Customer accounts; everywhere else they are refused.
func (s *Session) pickCustomerOpts(title string, generic bool) (*store.Customer, error) {
	u := s.ui
	for {
		u.Begin(title, "F3=EXIT  F4=CREATE CUSTOMER")
		t := u.S.Theme()
		u.S.Put(6, 3, "SEARCH BY ANY OF:", t.Label)
		u.S.Put(8, 6, "ACCOUNT NUMBER     C-01-268417584", t.Label)
		u.S.Put(9, 6, "PHONE NUMBER       4405551234", t.Label)
		u.S.Put(10, 6, "LAST NAME          SMITH  OR  SMITH,JOHN", t.Label)
		u.S.Put(11, 6, "BUSINESS NAME      ACME", t.Label)
		// The generic accounts are known only to supervisors and managers
		// (owner, 2026-12-31): no hint on any screen.
		u.S.Put(13, 3, "EVERY SALE AND WORK ORDER NEEDS AN ACCOUNT. NO WALK-INS.", t.Label)
		q, k, err := u.Prompt("SEARCH:", 40, term.KindUpper)
		if err != nil {
			return nil, err
		}
		if k.Is(term.KeyF3) || (q == "" && k.Is(term.KeyEnter)) {
			return nil, nil
		}
		if k.Is(term.KeyF4) {
			return s.createCustomer()
		}
		if store.IsGenericAccount(q) {
			if !generic {
				u.Message("C01W", "NO ACCOUNTS MATCH. F4 CREATES ONE") // same as a real miss
				continue
			}
			c, err := s.cfg.Store.Customer(s.ctx, q)
			if err != nil {
				s.fail(err)
				continue
			}
			return &c, nil
		}
		found, err := s.cfg.Store.FindCustomers(s.ctx, q, 16)
		if err != nil {
			s.fail(err)
			continue
		}
		if len(found) == 0 {
			u.Message("C01W", "NO ACCOUNTS MATCH. F4 CREATES ONE")
			continue
		}
		if len(found) == 1 {
			return &found[0], nil
		}
		rows := make([]string, 0, len(found))
		for _, c := range found {
			rows = append(rows, fmt.Sprintf("%-22s %-28s %s", c.Account, trunc(c.DisplayName(), 28), fmtPhone(c.Phone)))
		}
		more := ""
		if len(found) > 15 {
			rows = rows[:15]
			more = "MORE THAN 15 MATCH. NARROW THE SEARCH TO SEE THE REST"
		}
		i, err := s.listPick(title, fmt.Sprintf("%-22s %-28s %s", "ACCOUNT", "NAME", "PHONE"), rows, more)
		if err != nil {
			return nil, err
		}
		if i >= 0 {
			return &found[i], nil
		}
	}
}

func (s *Session) findAndViewCustomer() error {
	c, err := s.pickCustomer("VIEW CUSTOMER")
	if err != nil || c == nil {
		return err
	}
	return s.viewCustomer(c.Account)
}

// viewCustomer shows an account with its flags; lines can be changed and
// saved. F7 lists its work orders, F8 starts a new one.
func (s *Session) viewCustomer(account string) error {
	for {
		c, err := s.cfg.Store.Customer(s.ctx, account)
		if err != nil {
			s.fail(err)
			return nil
		}
		f := &term.Form{UI: s.ui, Title: "CUSTOMER ACCOUNT",
			Keys:   "F3=EXIT F6=QA FORM F7=WORK ORDERS F8=NEW WO F9=NEW SALE F12=SAVE",
			Fields: customerFields(&c, false, s.loc.Zone())}
		f.Extra = func(f *term.Form) {
			t := s.ui.S.Theme()
			if len(c.Flags) == 0 {
				return
			}
			col := 1
			s.ui.S.Put(19, col, "FLAGS:", t.Label)
			col = 8
			for _, fl := range c.Flags {
				a := t.Value
				if alarmFlags[fl] {
					a = t.Flag
				}
				s.ui.S.Put(19, col, fl, a)
				col += 3
			}
			if len(c.Flags) > 0 {
				s.ui.S.Put(20, 8, trunc(flagText[c.Flags[0]], 70), t.Label)
			}
		}
		before := snapshot(f)
		f.OnKey = func(f *term.Form, k term.Key) (bool, error) {
			switch k.Code {
			case term.KeyF6, term.KeyF7, term.KeyF8, term.KeyF9:
				return true, nil
			}
			return false, nil
		}
		res, k, err := f.Run()
		if err != nil {
			return err
		}
		changed := snapshot(f) != before
		if res == term.Exited {
			if changed {
				ok, err := s.ui.Confirm("MD02W LEAVE WITHOUT SAVING?")
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			return nil
		}
		if res == term.Accepted && changed {
			fillCustomer(f, &c)
			if err := s.cfg.Store.UpdateCustomer(s.ctx, c); err != nil {
				s.fail(err)
				continue
			}
			s.audit("CUST-CHG", c.Account)
			s.ui.Message("MD04I", "INFORMATION SAVED")
			continue
		}
		if res == term.Accepted {
			return nil
		}
		switch k.Code {
		case term.KeyF6:
			if c.Kind != "B" {
				s.ui.Message("C03W", "QUOTE ACCEPTANCE IS FOR BUSINESS ACCOUNTS")
				continue
			}
			err = s.printForm(&c, nil, []string{"QA"})
		case term.KeyF7:
			err = s.customerWorkOrders(&c)
		case term.KeyF8:
			err = s.newWorkOrder(&c)
		case term.KeyF9:
			err = s.newSale("TRANSACTION", &c, nil)
		}
		if err != nil {
			return err
		}
	}
}

func snapshot(f *term.Form) string {
	var b strings.Builder
	for _, fl := range f.Fields {
		b.WriteString(fl.Value)
		b.WriteByte(0)
	}
	return b.String()
}

// listPick shows numbered rows and returns the index picked, or -1.
func (s *Session) listPick(title, header string, rows []string, note string) (int, error) {
	u := s.ui
	for {
		u.Begin(title, "F3=EXIT")
		t := u.S.Theme()
		u.S.Put(4, 6, header, t.Title)
		for i, r := range rows {
			u.S.Put(5+i, 1, fmt.Sprintf("%3d.", i+1), t.Label)
			u.S.Put(5+i, 6, trunc(r, 74), t.Value)
		}
		if note != "" {
			u.S.Put(20, 6, note, t.Warning)
		}
		v, k, err := u.Prompt("ENTER LINE NUMBER:", 3, term.KindDigits)
		if err != nil {
			return -1, err
		}
		if k.Is(term.KeyF3) || v == "" {
			return -1, nil
		}
		var n int
		fmt.Sscan(v, &n)
		if n >= 1 && n <= len(rows) {
			return n - 1, nil
		}
		u.Message("F01E", "INVALID LINE NUMBER")
	}
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func fmtPhone(p string) string {
	if len(p) == 10 {
		return p[0:3] + "-" + p[3:6] + "-" + p[6:]
	}
	return p
}
