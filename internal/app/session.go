// Package app holds the SCIS screens: logon, menus, customers, work orders
// and sales. One Session runs per terminal connection.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/pay"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

const Version = "0.3.0"

type Config struct {
	Company  string // STRATFORD TECHNOLOGY
	Env      string // PROD, TEST, DEVT, EXPR (the server's environment)
	Store    *store.Store
	GLPI     glpi.Client
	SpoolDir string        // where receipt PDFs go until printers are wired
	Idle     time.Duration // screen lock after no keys (10 minutes)
	Log      *log.Logger
}

type Session struct {
	cfg    Config
	ctx    context.Context
	ui     *term.UI
	term   store.Terminal
	loc    store.Location
	user   store.User
	env    string // this logon's environment (TRAINING logons go purple)
	domain string
	reader pay.Simulator
}

// Run drives one terminal until the user exits or the connection drops.
func Run(ctx context.Context, cfg Config, t store.Terminal, in io.Reader, out io.Writer) error {
	if cfg.Idle == 0 {
		cfg.Idle = 10 * time.Minute
	}
	if cfg.Log == nil {
		cfg.Log = log.Default()
	}
	loc, err := cfg.Store.Location(ctx, t.Location)
	if err != nil {
		return fmt.Errorf("terminal %s location %s: %w", t.ID, t.Location, err)
	}
	scr := term.NewScreen(out, term.ThemeFor(cfg.Env))
	kb := term.NewKeyboard(in)
	kb.Idle = cfg.Idle
	ui := term.NewUI(scr, kb, term.Frame{Company: cfg.Company, Location: t.Location, Terminal: t.ID, Env: cfg.Env})
	// line 1 shows the location's own date and time, not the server's
	zone := loc.Zone()
	ui.Now = func() time.Time { return time.Now().In(zone) }
	s := &Session{cfg: cfg, ctx: ctx, ui: ui, term: t, loc: loc, env: cfg.Env}
	defer scr.Reset()
	for {
		ok, err := s.logon()
		if err != nil {
			return quiet(err)
		}
		if !ok {
			return nil
		}
		err = s.mainMenu()
		s.audit("LOGOFF", "")
		if errors.Is(err, term.ErrIdle) {
			// back to the logon screen with a note
			s.reset()
			s.ui.Message("L04I", "SIGNED OFF AFTER 10 MINUTES IDLE")
			continue
		}
		if err != nil {
			return quiet(err)
		}
		s.reset()
	}
}

// local shows a stored time on this location's clock.
func (s *Session) local(t time.Time) time.Time { return t.In(s.loc.Zone()) }

func quiet(err error) error {
	if errors.Is(err, term.ErrClosed) || errors.Is(err, term.ErrIdle) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (s *Session) reset() {
	s.user = store.User{}
	s.env = s.cfg.Env
	s.ui.F.User = ""
	s.ui.F.Operator = ""
	s.ui.F.Env = s.cfg.Env
	s.ui.S.SetTheme(term.ThemeFor(s.cfg.Env))
}

func (s *Session) audit(code, detail string) {
	if err := s.cfg.Store.Audit(s.ctx, s.user.Username, s.term.ID, code, detail); err != nil {
		s.cfg.Log.Printf("audit %s: %v", code, err)
	}
}

// fail shows a database or program error without leaking details.
func (s *Session) fail(err error) {
	s.cfg.Log.Printf("%s %s: %v", s.term.ID, s.user.Username, err)
	s.ui.Message("MD07E", "MODULE ERROR. PLEASE CONTACT SCIS IT SERVICES")
}

var domains = []term.Choice{{Code: "HOMEOFFICE"}, {Code: "HUB"}, {Code: "BRANCH"}, {Code: "MOBILE"}, {Code: "LOCAL"}}

var subsystems = []term.Choice{
	{Code: "TRAINING", Text: "TRAINING"},
	{Code: "FLDTEST", Text: "FIELD TEST"},
	{Code: "LEGACY", Text: "LEGACY APPLICATIONS"},
	{Code: "DRMGMTSYS", Text: "DISASTER MANAGEMENT"},
	{Code: "DEVLPMENT", Text: "DEVELOPMENT"},
	{Code: "SYSPRGM", Text: "SYSTEM PROGRAMMING"},
}

// subsystemEnv: which colors/environment a LOCAL sub-system logon runs in.
func subsystemEnv(sub, server string) string {
	switch sub {
	case "TRAINING":
		return "TRAINING"
	case "FLDTEST":
		return "TEST"
	case "DEVLPMENT", "SYSPRGM":
		return "DEVT"
	}
	return server
}

func (s *Session) logon() (bool, error) {
	u := s.ui
	tries := 0
	for {
		f := &term.Form{UI: u, Title: "SCIS LOGON", Keys: "F1=HELP  F3=EXIT  ^=BACK A FIELD", Top: 9, LabelW: 15,
			NoChangeLine: true,
			Fields: []*term.Field{
				{Label: "LOGON USERNAME", Width: 12, Required: true},
				{Label: "LOGON PASSWORD", Width: 32, Kind: term.KindPassword, Required: true},
				{Label: "LOGON DOMAIN", Kind: term.KindChoice, Required: true, Choices: domains, Value: s.term.Domain,
					Help: "PICK WHERE YOU WORK. LOCAL SIGNS ON TO A SUB-SYSTEM"},
				{Label: "SUB-SYSTEM", Kind: term.KindChoice, Required: true, Choices: subsystems,
					Hidden: func(f *term.Form) bool { return f.Get("LOGON DOMAIN") != "LOCAL" }},
			},
		}
		f.Extra = func(f *term.Form) {
			t := u.S.Theme()
			u.S.Put(5, 30, "S . C . I . S .", t.Title)
			u.S.Put(6, 20, "STRATFORD COMPANY INFORMATION SYSTEM", t.Title)
			u.S.Put(16, 5, fmt.Sprintf("TERMINAL ID: %-14s TERMINAL VERSION: %s", s.term.ID, Version), t.Label)
			u.S.Put(17, 5, fmt.Sprintf("LOCATION:    %-14s %s", s.loc.Code, s.loc.Name), t.Label)
			if s.cfg.Env != "PROD" {
				u.S.Put(19, 5, "*** "+s.cfg.Env+" SYSTEM - NOT FOR LIVE BUSINESS ***", t.Warning)
			}
		}
		res, _, err := f.Run()
		if err != nil {
			return false, err
		}
		if res == term.Exited {
			return false, nil
		}
		name := strings.ToUpper(f.Get("LOGON USERNAME"))
		domain := f.Get("LOGON DOMAIN")
		sub := f.Get("SUB-SYSTEM")
		if domain != "LOCAL" {
			sub = ""
		}
		usr, err := s.cfg.Store.CheckLogon(s.ctx, name, f.Get("LOGON PASSWORD"))
		switch {
		case errors.Is(err, store.ErrLocked):
			s.cfg.Store.Audit(s.ctx, name, s.term.ID, "L03LO", "logon refused, locked")
			u.Message("L03LO", "ACCOUNT LOCKED OUT. SEE INFOSEC TO UNLOCK")
			tries++
		case errors.Is(err, store.ErrBadLogon):
			s.cfg.Store.Audit(s.ctx, name, s.term.ID, "L01E", "bad username or password")
			u.Message("L01E", "USERNAME/PASSWORD INCORRECT")
			tries++
		case err != nil:
			s.cfg.Log.Printf("logon: %v", err)
			u.Message("L05IE", "SCIS SYSTEM DOWN. PLEASE CONTACT SCIS IT SERVICES")
			tries++
		case !usr.InDomain(domain) || (domain == "LOCAL" && !usr.InSubsystem(sub)):
			s.cfg.Store.Audit(s.ctx, name, s.term.ID, "L01E", "not allowed in domain "+domain+" "+sub)
			u.Message("L01E", "USERNAME/PASSWORD INCORRECT")
			tries++
		default:
			s.user = usr
			s.domain = domain
			s.env = s.cfg.Env
			if sub != "" {
				s.env = subsystemEnv(sub, s.cfg.Env)
			}
			s.reader = pay.Simulator{Env: s.env}
			u.F.User = usr.Username
			u.F.Operator = usr.OperatorLine()
			u.F.Env = s.env
			u.S.SetTheme(term.ThemeFor(s.env))
			s.audit("LOGON", strings.TrimSpace(domain+" "+sub))
			return true, nil
		}
		if tries >= store.MaxFailedLogons {
			u.Pause("TOO MANY TRIES. PRESS ENTER TO DISCONNECT.")
			return false, nil
		}
	}
}

// Main menu: the 2018 twelve departments, grouped in the Churchill Steel
// style. Options the job code doesn't open are hidden and the rest are
// numbered 1, 2, 3... in the order shown (see allowedMenu).
var mainMenu = []term.MenuItem{
	{Text: "STORE OPERATIONS"},
	{Num: 1, Text: "SALES DEPARTMENT", Code: "SALES"},
	{Num: 2, Text: "FRONT OFFICE / SERVICE", Code: "FRONT"},
	{Num: 10, Text: "WAREHOUSE FUNCTIONS", Code: "WHSE"},
	{Num: 4, Text: "TRANSPORTATION DEPARTMENT", Code: "TRANS"},
	{Text: "CORPORATE"},
	{Num: 6, Text: "ACCOUNTING DEPARTMENT", Code: "ACCT"},
	{Num: 7, Text: "HUMAN RESOURCES DEPARTMENT", Code: "HR"},
	{Num: 8, Text: "PUBLIC RELATIONS DEPARTMENT", Code: "PR"},
	{Num: 9, Text: "MARKETING DEPARTMENT", Code: "MKTG"},
	{Text: "TECHNOLOGY"},
	{Num: 3, Text: "INFORMATION TECHNOLOGY DEPT", Code: "IT"},
	{Num: 5, Text: "NETWORK ARCHITECTURE", Code: "NETARCH"},
	{Num: 11, Text: "FILE SYSTEM MAINTENANCE", Code: "FSM"},
	{Num: 12, Text: "SYSTEM SETTINGS", Code: "SYS"},
}

// allowed: drivers (MILES) get the Transportation menu with only ADD MILES
// FOR WEEK.
func (s *Session) allowed(code string) bool {
	return s.user.Has(code) || (code == "TRANS" && s.user.Has("MILES"))
}

func (s *Session) allowedMenu(items []term.MenuItem) []term.MenuItem {
	var out []term.MenuItem
	for i, it := range items {
		if it.Code == "" {
			// keep a heading only if something under it is allowed
			for _, next := range items[i+1:] {
				if next.Code == "" {
					break
				}
				if s.allowed(next.Code) {
					out = append(out, it)
					break
				}
			}
			continue
		}
		if s.allowed(it.Code) {
			out = append(out, it)
		}
	}
	// Number what's left 1, 2, 3... in the order shown (owner, 2026-12-31),
	// so nobody sees gaps for menus they can't open.
	n := 0
	for i := range out {
		if out[i].Code != "" {
			n++
			out[i].Num = n
		}
	}
	return out
}

func (s *Session) mainMenu() error {
	items := s.allowedMenu(mainMenu)
	for {
		m := &term.Menu{UI: s.ui, Title: "MAIN MENU", Keys: "F1=HELP  F3=LOGOFF",
			Items: items, Note: s.user.JobCode + " " + s.user.JobTitle}
		code, err := m.Run()
		if err != nil {
			return err
		}
		switch code {
		case "":
			ok, err := s.ui.Confirm("LOG OFF?")
			if err != nil {
				return err
			}
			if ok {
				return nil
			}
		case "SALES":
			err = s.salesMenu()
		case "FRONT":
			err = s.frontMenu()
		case "SYS":
			err = s.systemMenu()
		case "TRANS":
			err = s.transMenu()
		case "HR":
			err = s.hrMenu()
		default:
			s.ui.Message("L04I", "THAT DEPARTMENT IS NOT BUILT YET")
		}
		if err != nil {
			return err
		}
	}
}

func (s *Session) salesMenu() error {
	items := []term.MenuItem{
		{Text: "ORDERS"},
		{Num: 1, Text: "CREATE NEW ORDER (TRANSACTION)", Code: "NEW"},
		{Num: 2, Text: "VIEW PAST ORDER / REPRINT", Code: "VIEW"},
		{Text: "CUSTOMERS"},
		{Num: 3, Text: "VIEW CUSTOMER", Code: "VCUST"},
		{Num: 4, Text: "CREATE CUSTOMER", Code: "NCUST"},
		{Text: "NOT BUILT YET"},
		{Num: 5, Text: "CREATE NEW QUOTE", Code: "NB"},
		{Num: 6, Text: "VIEW PAST QUOTE", Code: "NB"},
		{Num: 7, Text: "CHECK WHSE STOCK LEVELS", Code: "NB"},
		{Num: 8, Text: "SALES REPORTS", Code: "NB"},
	}
	for {
		code, err := (&term.Menu{UI: s.ui, Title: "SALES MENU", Keys: "F1=HELP  F3=EXIT", Items: items}).Run()
		if err != nil || code == "" {
			return err
		}
		switch code {
		case "NEW":
			err = s.startSale()
		case "VIEW":
			err = s.viewSale()
		case "VCUST":
			err = s.findAndViewCustomer()
		case "NCUST":
			_, err = s.createCustomer()
		default:
			s.ui.Message("L04I", "THAT OPTION IS NOT BUILT YET")
		}
		if err != nil {
			return err
		}
	}
}

func (s *Session) frontMenu() error {
	items := []term.MenuItem{
		{Text: "SERVICE COUNTER"},
		{Num: 1, Text: "NEW WORK ORDER (CHECK IN)", Code: "NWO"},
		{Num: 2, Text: "VIEW WORK ORDER", Code: "VWO"},
		{Num: 3, Text: "OPEN WORK ORDERS AT THIS LOCATION", Code: "OWO"},
		{Num: 4, Text: "CHECKOUT / PICKUP (JOB INVOICE)", Code: "PICK"},
		{Text: "CUSTOMERS"},
		{Num: 5, Text: "VIEW CUSTOMER", Code: "VCUST"},
		{Num: 6, Text: "CREATE CUSTOMER", Code: "NCUST"},
	}
	for {
		code, err := (&term.Menu{UI: s.ui, Title: "FRONT OFFICE MENU", Keys: "F1=HELP  F3=EXIT", Items: items}).Run()
		if err != nil || code == "" {
			return err
		}
		switch code {
		case "NWO":
			err = s.newWorkOrder(nil)
		case "VWO":
			err = s.findAndViewWorkOrder()
		case "OWO":
			err = s.openWorkOrders()
		case "PICK":
			err = s.pickup()
		case "VCUST":
			err = s.findAndViewCustomer()
		case "NCUST":
			_, err = s.createCustomer()
		}
		if err != nil {
			return err
		}
	}
}

func (s *Session) systemMenu() error {
	for {
		mode := "PROMPT (POP-UP EACH CHARGE)"
		if s.reader.Auto {
			mode = "AUTO (.01 DECLINES, .02 TIMES OUT)"
		}
		items := []term.MenuItem{
			{Text: "THIS TERMINAL"},
			{Num: 1, Text: "TERMINAL INFORMATION", Code: "TERM"},
			{Num: 2, Text: "SIMULATED READER: " + mode, Code: "SIM"},
		}
		code, err := (&term.Menu{UI: s.ui, Title: "SYSTEM SETTINGS", Keys: "F1=HELP  F3=EXIT", Items: items}).Run()
		if err != nil || code == "" {
			return err
		}
		switch code {
		case "SIM":
			s.reader.Auto = !s.reader.Auto
			s.ui.Message("MD04I", "SIMULATED READER MODE CHANGED FOR THIS SIGN-ON")
		case "TERM":
			f := &term.Form{UI: s.ui, Title: "TERMINAL INFORMATION", Keys: "F3=EXIT", Fields: []*term.Field{
				{Label: "TERMINAL ID", Value: s.term.ID, ReadOnly: true},
				{Label: "LOCATION", Value: s.loc.Code + " " + s.loc.Name, ReadOnly: true},
				{Label: "DEFAULT DOMAIN", Value: s.term.Domain, ReadOnly: true},
				{Label: "PRINTER", Value: or(s.term.Printer, "PDF SPOOL"), ReadOnly: true},
				{Label: "CASH DRAWER", Value: or(s.term.Drawer, "SIMULATED"), ReadOnly: true},
				{Label: "PINPAD", Value: s.term.Pinpad, ReadOnly: true},
				{Label: "GLPI", Value: s.cfg.GLPI.Name(), ReadOnly: true},
				{Label: "ENVIRONMENT", Value: s.env, ReadOnly: true},
				{Label: "VERSION", Value: Version, ReadOnly: true},
			}}
			if _, _, err := f.Run(); err != nil {
				return err
			}
		}
	}
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
