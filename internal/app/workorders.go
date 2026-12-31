package app

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/receipt"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

var laborChoices = []term.Choice{
	{Code: "017", Text: "STANDARD 60.00/HR"},
	{Code: "018", Text: "EXPRESS 80.00/HR"},
	{Code: "019", Text: "BUSINESS NO SLA 80.00/HR"},
}

var formNames = map[string]string{
	"SA": "SERVICE AUTHORIZATION",
	"EC": "ESTIMATE CHANGE",
}

func (s *Session) newWorkOrder(c *store.Customer) error {
	if c == nil {
		var err error
		c, err = s.pickCustomer("NEW WO - FIND CUSTOMER")
		if err != nil || c == nil {
			return err
		}
	}
	if c.HasFlag("RU") || c.HasFlag("DU") {
		s.ui.Message("C02E", "ACCOUNT IS RESTRICTED. SEE A MANAGER")
		return nil
	}
	labor := "017"
	if c.Kind == "B" {
		labor = "019"
	}
	f := &term.Form{UI: s.ui, Title: "NEW WORK ORDER", Keys: "F1=HELP  F3=EXIT  F12=SAVE  ^=BACK", NewRecord: true,
		Fields: []*term.Field{
			{Label: "CUSTOMER", Value: c.Account + " " + c.DisplayName(), ReadOnly: true},
			{Label: "GLPI TICKET #", Width: 9, Kind: term.KindDigits,
				Help: "LEAVE BLANK AND SCIS OPENS A NEW GLPI TICKET"},
			{Label: "DEVICE", Width: 40, Required: true, Help: "MAKE AND MODEL, E.G. DELL OPTIPLEX 3040"},
			{Label: "SERIAL NUMBER", Width: 25},
			{Label: "PROBLEM", Width: 55, Kind: term.KindUpper, Required: true},
			{Label: "LABOR RATE", Kind: term.KindChoice, Required: true, Choices: laborChoices, Value: labor},
			{Label: "ESTIMATE", Width: 10, Kind: term.KindMoney, Required: true,
				Help: "WHAT THE CUSTOMER AGREED TO. GOING OVER IT NEEDS AN ESTIMATE CHANGE (EC)"},
		}}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	est, _ := term.ParseMoney(f.Get("ESTIMATE"))
	item, _ := strconv.Atoi(f.Get("LABOR RATE"))
	w := &store.WorkOrder{Account: c.Account, Location: s.loc.Code, Device: f.Get("DEVICE"),
		Serial: f.Get("SERIAL NUMBER"), Problem: f.Get("PROBLEM"), LaborItem: item, EstimateCents: est,
		CreatedBy: s.user.Username}
	if t := f.Get("GLPI TICKET #"); t != "" {
		w.GLPITicket, _ = strconv.ParseInt(t, 10, 64)
		if _, err := s.cfg.GLPI.Ticket(s.ctx, w.GLPITicket); err != nil {
			s.ui.Message("G01E", "GLPI TICKET NOT FOUND")
			return nil
		}
	} else {
		id, err := s.cfg.GLPI.CreateTicket(s.ctx, w.Device+" - "+w.Problem, "OPENED FROM SCIS FOR "+c.Account)
		if err != nil {
			s.cfg.Log.Printf("glpi create: %v", err)
			s.ui.Message("G02E", "COULD NOT OPEN A GLPI TICKET. TRY AGAIN")
			return nil
		}
		w.GLPITicket = id
	}
	if err := s.cfg.Store.CreateWorkOrder(s.ctx, w, s.term.ID); err != nil {
		s.fail(err)
		return nil
	}
	s.audit("WO-NEW", w.No)
	s.ui.Message("MD04I", fmt.Sprintf("WORK ORDER %s CHECKED IN ON GLPI TICKET %d", w.No, w.GLPITicket))
	return s.viewWorkOrder(w.No)
}

func (s *Session) findAndViewWorkOrder() error {
	v, k, err := s.ui.Prompt("WORK ORDER # (WO-#########) OR F4 FOR A CUSTOMER:", 12, term.KindUpper)
	if err != nil || k.Is(term.KeyF3) {
		return err
	}
	if k.Is(term.KeyF4) {
		c, err := s.pickCustomer("WO - FIND CUSTOMER")
		if err != nil || c == nil {
			return err
		}
		return s.customerWorkOrders(c)
	}
	if v == "" {
		return nil
	}
	if !strings.HasPrefix(v, "WO-") {
		v = "WO-" + v
	}
	return s.viewWorkOrder(v)
}

func (s *Session) woRows(list []store.WorkOrder) []string {
	rows := make([]string, 0, len(list))
	for _, w := range list {
		rows = append(rows, fmt.Sprintf("%-13s %-2s %-30s %s", w.No, w.Status, trunc(w.Device, 30), s.local(w.CreatedAt).Format("01/02/06")))
	}
	return rows
}

func (s *Session) customerWorkOrders(c *store.Customer) error {
	list, err := s.cfg.Store.WorkOrdersFor(s.ctx, c.Account)
	if err != nil {
		s.fail(err)
		return nil
	}
	if len(list) == 0 {
		s.ui.Message("W01I", "NO WORK ORDERS FOR THIS ACCOUNT")
		return nil
	}
	if len(list) > 15 {
		list = list[:15]
	}
	i, err := s.listPick("CUSTOMER WORK ORDERS", fmt.Sprintf("%-13s %-2s %-30s %s", "WORK ORDER", "ST", "DEVICE", "IN"), s.woRows(list), "")
	if err != nil || i < 0 {
		return err
	}
	return s.viewWorkOrder(list[i].No)
}

func (s *Session) openWorkOrders() error {
	list, err := s.cfg.Store.OpenWorkOrders(s.ctx, s.loc.Code)
	if err != nil {
		s.fail(err)
		return nil
	}
	if len(list) == 0 {
		s.ui.Message("W01I", "NO OPEN WORK ORDERS AT "+s.loc.Code)
		return nil
	}
	note := ""
	if len(list) > 15 {
		list, note = list[:15], "OLDEST 15 SHOWN"
	}
	i, err := s.listPick("OPEN WORK ORDERS - "+s.loc.Code, fmt.Sprintf("%-13s %-2s %-30s %s", "WORK ORDER", "ST", "DEVICE", "IN"), s.woRows(list), note)
	if err != nil || i < 0 {
		return err
	}
	return s.viewWorkOrder(list[i].No)
}

func (s *Session) laborRate(item int) int64 {
	it, err := s.cfg.Store.Item(s.ctx, item)
	if err != nil {
		return 6000
	}
	return it.PriceCents
}

// viewWorkOrder: details (changeable), F7 status, F8 labor from GLPI, F9 history.
func (s *Session) viewWorkOrder(no string) error {
	for {
		w, err := s.cfg.Store.WorkOrder(s.ctx, no)
		if errors.Is(err, store.ErrNotFound) {
			s.ui.Message("W02E", "WORK ORDER NOT FOUND")
			return nil
		}
		if err != nil {
			s.fail(err)
			return nil
		}
		c, _ := s.cfg.Store.Customer(s.ctx, w.Account)
		closed := w.Status == "PU" || w.Status == "CX"
		f := &term.Form{UI: s.ui, Title: "WORK ORDER " + w.No,
			Keys: "F3=EXIT F6=FORMS F7=STATUS F8=LABOR FROM GLPI F9=HISTORY F12=SAVE",
			Fields: []*term.Field{
				{Label: "CUSTOMER", Value: w.Account + " " + c.DisplayName(), ReadOnly: true},
				{Label: "GLPI TICKET #", Value: fmt.Sprint(w.GLPITicket), ReadOnly: true},
				{Label: "STATUS", Value: w.Status + " " + store.WOStatusText(w.Status), ReadOnly: true},
				{Label: "CHECKED IN", Value: s.local(w.CreatedAt).Format("01/02/06 15:04") + " BY " + w.CreatedBy, ReadOnly: true},
				{Label: "DEVICE", Width: 40, Required: true, Value: w.Device, ReadOnly: closed},
				{Label: "SERIAL NUMBER", Width: 25, Value: w.Serial, ReadOnly: closed},
				{Label: "PROBLEM", Width: 55, Required: true, Value: w.Problem, ReadOnly: closed},
				{Label: "LABOR RATE", Kind: term.KindChoice, Choices: laborChoices, Value: fmt.Sprintf("%03d", w.LaborItem), ReadOnly: closed},
				{Label: "ESTIMATE", Width: 10, Kind: term.KindMoney, Value: term.Money(w.EstimateCents), ReadOnly: closed},
			}}
		f.OnKey = func(f *term.Form, k term.Key) (bool, error) {
			return k.Code == term.KeyF6 || k.Code == term.KeyF7 || k.Code == term.KeyF8 || k.Code == term.KeyF9, nil
		}
		before := snapshot(f)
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
		if res == term.Accepted {
			if !changed {
				return nil
			}
			w.Device, w.Serial, w.Problem = f.Get("DEVICE"), f.Get("SERIAL NUMBER"), f.Get("PROBLEM")
			w.LaborItem, _ = strconv.Atoi(f.Get("LABOR RATE"))
			newEst, _ := term.ParseMoney(or(strings.ReplaceAll(f.Get("ESTIMATE"), ",", ""), "0"))
			if newEst > w.EstimateCents && w.Status != "CI" {
				s.ui.Message("W03E", "RAISING THE ESTIMATE NEEDS AN ESTIMATE CHANGE: MOVE TO WA")
				continue
			}
			w.EstimateCents = newEst
			if err := s.cfg.Store.UpdateWorkOrderDetails(s.ctx, w); err != nil {
				s.fail(err)
				continue
			}
			s.audit("WO-CHG", w.No)
			s.ui.Message("MD04I", "INFORMATION SAVED")
			continue
		}
		switch k.Code {
		case term.KeyF6:
			err = s.printForm(&c, &w, []string{"SA", "EC", "DW", "RR"})
		case term.KeyF7:
			err = s.changeStatus(w)
		case term.KeyF8:
			err = s.showLabor(w)
		case term.KeyF9:
			err = s.showHistory(w)
		}
		if err != nil {
			return err
		}
	}
}

func (s *Session) changeStatus(w store.WorkOrder) error {
	next := store.WONextStatuses(w.Status)
	if len(next) == 0 {
		if w.Status == "RP" {
			s.ui.Message("W04I", "READY FOR PICKUP. USE CHECKOUT / PICKUP TO CLOSE IT")
		} else {
			s.ui.Message("MD03I", "THIS WORK ORDER IS CLOSED (READ ONLY)")
		}
		return nil
	}
	choices := make([]term.Choice, 0, len(next))
	for _, n := range next {
		choices = append(choices, term.Choice{Code: n, Text: store.WOStatusText(n)})
	}
	to, k, err := s.ui.DropDown(9, 30, "NEW STATUS", choices, "")
	if err != nil || !k.Is(term.KeyEnter) {
		return err
	}
	note := ""
	if gate := store.WOGate(w.Status, to); gate != "" {
		ok, err := s.ui.Confirm(fmt.Sprintf("%s (%s) SIGNED ON PAPER AND SCANNED?", formNames[gate], gate))
		if err != nil {
			return err
		}
		if !ok {
			s.ui.Message("W05E", "GET THE "+formNames[gate]+" SIGNED FIRST")
			return nil
		}
		note = gate + " SIGNED - PAPER"
	}
	if to == "QC" || to == "RP" {
		t, err := s.cfg.GLPI.Ticket(s.ctx, w.GLPITicket)
		if err == nil {
			labor := glpi.LaborCents(t.TotalMinutes(), s.laborRate(w.LaborItem))
			if labor > w.EstimateCents {
				s.ui.Message("W06W", fmt.Sprintf("LABOR %s IS OVER THE %s ESTIMATE. MOVE TO WA FOR APPROVAL",
					term.Money(labor), term.Money(w.EstimateCents)))
				return nil
			}
		}
	}
	if to == "CX" {
		ok, err := s.ui.Confirm("CANCEL THIS WORK ORDER?")
		if err != nil || !ok {
			return err
		}
	}
	if err := s.cfg.Store.MoveWorkOrder(s.ctx, w.No, to, note, s.user.Username, s.term.ID, false); err != nil {
		if errors.Is(err, store.ErrBadMove) {
			s.ui.Message("W07E", "THAT STATUS CHANGE IS NOT ALLOWED")
			return nil
		}
		s.fail(err)
		return nil
	}
	s.audit("WO-STATUS", w.No+" "+w.Status+">"+to)
	s.ui.Message("MD04I", "STATUS NOW "+to+" "+store.WOStatusText(to))
	return nil
}

// showLabor lists the GLPI tasks and the exact-minute charge.
func (s *Session) showLabor(w store.WorkOrder) error {
	u := s.ui
	t, err := s.cfg.GLPI.Ticket(s.ctx, w.GLPITicket)
	if err != nil {
		u.Message("G03E", "CANNOT READ GLPI TICKET")
		return nil
	}
	rate := s.laborRate(w.LaborItem)
	u.Begin(fmt.Sprintf("LABOR - GLPI %d", t.ID), "F3=EXIT")
	th := u.S.Theme()
	u.S.Put(16, 1, "SOURCE: "+s.cfg.GLPI.Name(), th.Label)
	u.S.Put(4, 1, fmt.Sprintf("%-10s %-8s %10s  %s", "DATE", "TECH", "TIME", "WORK DONE"), th.Title)
	row := 5
	for _, k := range t.TimedTasks() {
		if row > 15 {
			break
		}
		u.S.Put(row, 1, fmt.Sprintf("%-10s %-8s %10s  %s", s.local(k.Date).Format("01/02/06"), trunc(k.Tech, 8),
			glpi.Duration(k.Minutes), trunc(strings.ToUpper(k.Content), 46)), th.Value)
		row++
	}
	mins := t.TotalMinutes()
	labor := glpi.LaborCents(mins, rate)
	u.S.Put(17, 1, fmt.Sprintf("TICKET STATUS: %-10s TOTAL TIME: %s (%d MIN, NOT ROUNDED)", t.Status, glpi.Duration(mins), mins), th.Label)
	u.S.Put(18, 1, fmt.Sprintf("LABOR: %d MIN x %s/HR / 60 = %s", mins, term.Money(rate), term.Money(labor)), th.Title)
	u.S.Put(19, 1, fmt.Sprintf("ESTIMATE: %s", term.Money(w.EstimateCents)), th.Label)
	if labor > w.EstimateCents {
		u.S.Put(19, 30, "OVER ESTIMATE - NEEDS APPROVAL (WA)", th.Flag)
	}
	if !t.Solved() {
		u.Message("G04W", "TICKET NOT SOLVED YET. CHARGES MAY STILL CHANGE")
	}
	_, err = u.Pause("PRESS ENTER TO RETURN")
	return err
}

func (s *Session) showHistory(w store.WorkOrder) error {
	entries, err := s.cfg.Store.WorkOrderLog(s.ctx, w.No)
	if err != nil {
		s.fail(err)
		return nil
	}
	u := s.ui
	u.Begin("HISTORY - "+w.No, "F3=EXIT")
	th := u.S.Theme()
	u.S.Put(4, 1, fmt.Sprintf("%-14s %-7s %-10s %-11s %s", "DATE/TIME", "MOVE", "USER", "TERMINAL", "NOTE"), th.Title)
	start := 0
	if len(entries) > 15 {
		start = len(entries) - 15
	}
	for i, e := range entries[start:] {
		move := or(e.From, "--") + ">" + e.To
		u.S.Put(5+i, 1, fmt.Sprintf("%-14s %-7s %-10s %-11s %s", s.local(e.At).Format("01/02/06 15:04"), move,
			trunc(e.User, 10), trunc(e.Terminal, 11), trunc(e.Note, 33)), th.Value)
	}
	_, err = u.Pause("PRESS ENTER TO RETURN")
	return err
}

// printForm prints a signature form (plain ASCII, one page, with a barcode
// so the signed scan files itself).
func (s *Session) printForm(c *store.Customer, w *store.WorkOrder, codes []string) error {
	choices := make([]term.Choice, len(codes))
	for i, code := range codes {
		choices[i] = term.Choice{Code: code, Text: receipt.FormNames[code]}
	}
	code, k, err := s.ui.DropDown(6, 30, "PRINT FORM", choices, codes[0])
	if err != nil || !k.Is(term.KeyEnter) {
		return err
	}
	d := receipt.FormData{Company: s.cfg.Company, Location: s.loc, Customer: *c, WorkOrder: w,
		Operator: s.user.OperatorNo, Env: s.env, UnclaimedDays: 90, Warranty: "30 days parts and labor"}
	if mgr, err := s.cfg.Store.ManagerName(s.ctx, s.loc); err == nil {
		d.Manager = mgr
	}
	if diag, err := s.cfg.Store.Item(s.ctx, 22); err == nil {
		d.DiagFeeCents = diag.PriceCents
	}
	if w != nil && code == "EC" {
		if t, err := s.cfg.GLPI.Ticket(s.ctx, w.GLPITicket); err == nil {
			d.NewTotalCents = glpi.LaborCents(t.TotalMinutes(), s.laborRate(w.LaborItem))
		}
	}
	pg, err := receipt.FormText(code, d)
	if err != nil {
		s.fail(err)
		return nil
	}
	name := code + "-" + c.Account
	if w != nil {
		name = code + "-" + w.No
	}
	where, err := s.spool(name, []receipt.Page{pg})
	if err != nil {
		s.fail(err)
		return nil
	}
	s.audit("FORM-PRINT", name+" "+receipt.FormVersion)
	s.ui.Message("MD04I", trunc(receipt.FormNames[code]+" PRINTED TO "+where, 70))
	return nil
}
