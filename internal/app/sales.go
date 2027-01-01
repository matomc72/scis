package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/pay"
	"github.com/matomc72/scis/internal/receipt"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

// jobCtx carries a work order into its job invoice.
type jobCtx struct {
	wo     store.WorkOrder
	ticket glpi.Ticket
	rate   int64
}

const saleKeys = "F3=CANCEL F7=ADD ITEM F8=CHANGE LINE ITEM F9=VOID LINE F12=TENDER"

func (s *Session) drawSale(sale *store.Sale, c *store.Customer, title string) {
	u := s.ui
	th := u.S.Theme()
	sale.Totals()
	keys := saleKeys
	if strings.HasPrefix(title, "TENDER") {
		keys = "F3=BACK TO THE ORDER (BEFORE ANY CARD IS CHARGED)"
	}
	u.Begin(title, keys)
	cust := "NO ACCOUNT"
	if c != nil {
		cust = c.Account + "  " + c.DisplayName()
		if c.IsGeneric() { // no account number on screen
			cust = strings.ToUpper(c.ReceiptName()) + "  (SO " + strings.ToLower(sale.OverrideBy) + ")"
		}
	}
	u.S.Put(4, 1, "CUSTOMER: ", th.Label)
	u.S.Put(4, 11, trunc(cust, 55), th.Value)
	if c != nil {
		col := 68
		for _, fl := range c.Flags {
			if alarmFlags[fl] && col < 78 {
				u.S.Put(4, col, fl, th.Flag)
				col += 3
			}
		}
	}
	u.S.Put(5, 1, fmt.Sprintf("%-3s %-2s %-6s %-34s %3s %-3s %9s %10s", "#", "LC", "ITEM", "DESCRIPTION", "QTY", "TAX", "PRICE", "TOTAL"), th.Title)
	start := 0
	if len(sale.Lines) > 12 {
		start = len(sale.Lines) - 12
	}
	for i, l := range sale.Lines[start:] {
		tax := "N"
		if l.Tax == "T1" {
			tax = "T"
		}
		u.S.Put(6+i, 1, fmt.Sprintf("%-3d %-2s %06d %-34s %3d %-3s %9s %10s", start+i+1, l.LC, l.ItemNo,
			trunc(l.Description, 34), l.Qty, tax, term.Money(l.PriceCents), term.Money(l.TotalCents)), th.Value)
	}
	if start > 0 {
		u.S.Put(5, 72, "MORE ^", th.Warning)
	}
	u.S.Put(18, 46, fmt.Sprintf("SUBTOTAL %22s", term.Money(sale.SubtotalCents)), th.Label)
	u.S.Put(19, 46, fmt.Sprintf("TAX 1 (%d.%02d%%) %16s", sale.TaxRateBP/100, sale.TaxRateBP%100, term.Money(sale.TaxCents)), th.Label)
	u.S.Put(20, 46, fmt.Sprintf("TOTAL    %22s", term.Money(sale.TotalCents)), th.Title)
	if sale.DocKind == "INVOICE" {
		u.S.Put(18, 1, "JOB INVOICE", th.Title)
	} else {
		u.S.Put(18, 1, "TRANSACTION (MERCHANDISE)", th.Title)
	}
	if s.env != "PROD" {
		u.S.Put(20, 1, s.env+" - NOT A REAL SALE", th.Warning)
	}
}

// startSale is SALES > CREATE NEW ORDER: no walk-ins, so it asks for the
// customer first. Typing 42 or 52 picks a generic account (with an SO).
func (s *Session) startSale() error {
	c, approver, err := s.saleCustomer()
	if err != nil || c == nil {
		return err
	}
	return s.newSaleBy("TRANSACTION", c, nil, approver)
}

// saleCustomer finds the account for a sale. The generic accounts 42
// (consumer) and 52 (business) need a supervisor override (SO) because they
// are harder to track for returns; the approver is returned.
func (s *Session) saleCustomer() (*store.Customer, string, error) {
	for {
		c, err := s.pickCustomerOpts("NEW ORDER - FIND CUSTOMER", true)
		if err != nil || c == nil {
			return nil, "", err
		}
		if !c.IsGeneric() {
			return c, "", nil
		}
		appr, err := s.keyTurn("SO", "SUPERVISOR OVERRIDE NEEDED")
		if err != nil {
			return nil, "", err
		}
		if appr != "" {
			s.audit("SO-GENERIC", c.Account+" approved by "+appr)
			s.ui.Message("MD04I", "SUPERVISOR OVERRIDE BY "+strings.ToLower(appr))
			return c, appr, nil
		}
	}
}

func (s *Session) newSale(kind string, c *store.Customer, job *jobCtx) error {
	if c != nil && c.IsGeneric() {
		// generic accounts only through CREATE NEW ORDER, with an SO
		s.ui.Message("C01W", "NO ACCOUNTS MATCH. F4 CREATES ONE")
		return nil
	}
	return s.newSaleBy(kind, c, job, "")
}

func (s *Session) newSaleBy(kind string, c *store.Customer, job *jobCtx, override string) error {
	if c == nil {
		s.ui.Message("C04E", "EVERY SALE NEEDS A CUSTOMER ACCOUNT")
		return nil
	}
	sale := &store.Sale{DocKind: kind, Location: s.loc.Code, Terminal: s.term.ID, User: s.user.Username,
		TaxRateBP: s.loc.TaxRateBP, Env: s.env, Account: c.Account, OverrideBy: override}
	title := "CREATE NEW ORDER"
	if job != nil {
		sale.WONo = job.wo.No
		title = "JOB INVOICE " + job.wo.No
		mins := job.ticket.TotalMinutes()
		sale.Lines = append(sale.Lines, store.SaleLine{LC: "IV", ItemNo: job.wo.LaborItem, Qty: 1, Tax: "N",
			Description: fmt.Sprintf("LABOR %s @ %s/HR (GLPI %d)", glpi.Duration(mins), term.Money(job.rate), job.ticket.ID),
			PriceCents:  glpi.LaborCents(mins, job.rate)})
	}
	u := s.ui
	for {
		s.drawSale(sale, c, title)
		v, k, err := u.Prompt("ITEM # (BLANK OR F12 = TENDER):", 7, term.KindDigits)
		if err != nil {
			return err
		}
		u.ClearMessage()
		switch {
		case k.Is(term.KeyF3):
			if len(sale.Lines) == 0 {
				return nil
			}
			ok, err := u.Confirm("CANCEL THIS ORDER?")
			if err != nil {
				return err
			}
			if ok {
				s.audit("SALE-CANCEL", sale.WONo)
				return nil
			}
		case k.Is(term.KeyF8):
			if err := s.changeLine(sale, job != nil); err != nil {
				return err
			}
		case k.Is(term.KeyF9):
			if err := s.voidLine(sale, job != nil); err != nil {
				return err
			}
		case k.Is(term.KeyF12) || (k.Is(term.KeyEnter) && v == ""):
			if len(sale.Lines) == 0 {
				u.Message("S01E", "NO ITEMS ON THIS ORDER")
				continue
			}
			sale.Totals()
			done, err := s.tender(sale, c, title)
			if err != nil {
				return err
			}
			if done {
				return s.finishSale(sale, c, job)
			}
		case v != "" || k.Is(term.KeyF7):
			if v == "" {
				continue
			}
			if err := s.addItem(sale, v, job != nil); err != nil {
				return err
			}
		}
	}
}

func (s *Session) addItem(sale *store.Sale, v string, invoice bool) error {
	u := s.ui
	no, _ := strconv.Atoi(v)
	it, err := s.cfg.Store.Item(s.ctx, no)
	if errors.Is(err, store.ErrNotFound) {
		u.Message("I01E", "ITEM NUMBER NOT FOUND")
		return nil
	}
	if err != nil {
		s.fail(err)
		return nil
	}
	if it.Status == "C" || it.Status == "D" {
		u.Message("I02E", "ITEM IS CANCELLED OR DELETED")
		return nil
	}
	if no == 96 || no == 97 {
		u.Message("L04I", "PAYMENT ITEMS (096/097) ARE NOT BUILT YET")
		return nil
	}
	if !invoice && it.Service && (it.PriceCents > 0 || it.EnterPrice) {
		u.Message("I03E", "SERVICE ITEMS GO ON A WORK ORDER AND ITS JOB INVOICE")
		return nil
	}
	line := store.SaleLine{ItemNo: it.No, Description: it.Description, Qty: 1, Tax: it.Tax, PriceCents: it.PriceCents}
	if it.EnterDesc {
		d, k, err := u.Prompt("DESCRIPTION:", 40, term.KindUpper)
		if err != nil {
			return err
		}
		if k.Is(term.KeyF3) || d == "" {
			return nil
		}
		line.Description = d
	}
	if it.EnterPrice {
		p, k, err := u.Prompt("PRICE:", 10, term.KindMoney)
		if err != nil {
			return err
		}
		if k.Is(term.KeyF3) || p == "" {
			return nil
		}
		cents, perr := term.ParseMoney(p)
		if perr != nil || cents <= 0 {
			u.Message("V02E", "INVALID AMOUNT")
			return nil
		}
		line.PriceCents = cents
	}
	if it.Service && it.PriceCents == 0 && !it.EnterPrice {
		line.LC = "CI" // courtesy install
	} else if invoice && it.Service {
		line.LC = "IV"
	}
	// same item scanned again: add to its quantity (unless priced by hand)
	for i := range sale.Lines {
		l := &sale.Lines[i]
		if l.ItemNo == line.ItemNo && l.PriceCents == line.PriceCents && l.Description == line.Description && l.LC != "PO" && !it.EnterPrice {
			l.Qty++
			return nil
		}
	}
	sale.Lines = append(sale.Lines, line)
	return nil
}

func (s *Session) askLine(sale *store.Sale) (int, error) {
	v, k, err := s.ui.Prompt("LINE #:", 3, term.KindDigits)
	if err != nil || k.Is(term.KeyF3) || v == "" {
		return -1, err
	}
	n, _ := strconv.Atoi(v)
	if n < 1 || n > len(sale.Lines) {
		s.ui.Message("F01E", "INVALID LINE NUMBER")
		return -1, nil
	}
	return n - 1, nil
}

// keyTurn is the 2018 2-key turn (M05K2): a second person with the needed
// endorsement signs in to approve. Returns the approver.
func (s *Session) keyTurn(endorsement, why string) (string, error) {
	if s.user.Endorsed(endorsement) {
		s.audit("ENDORSED", s.user.Username+" "+endorsement+" "+why)
		return s.user.Username, nil
	}
	return s.twoKeyTurn(endorsement, why)
}

// twoKeyTurn asks someone else who has the endorsement to type their
// username and password on this terminal.
func (s *Session) twoKeyTurn(endorsement, why string) (string, error) {
	u := s.ui
	u.Message("M05K2", "2-KEY TURN: "+why)
	name, k, err := u.Prompt("APPROVER USERNAME:", 12, term.KindUpper)
	if err != nil || k.Is(term.KeyF3) || name == "" {
		return "", err
	}
	pw, k, err := u.Prompt("APPROVER PASSWORD:", 32, term.KindPassword)
	if err != nil || k.Is(term.KeyF3) {
		return "", err
	}
	if strings.EqualFold(name, s.user.Username) {
		u.Message("M05K2", "THE APPROVER MUST BE SOMEONE ELSE")
		return "", nil
	}
	appr, err := s.cfg.Store.CheckLogon(s.ctx, name, pw)
	if err != nil || !appr.Endorsed(endorsement) {
		s.audit("M05K2-FAIL", name+" "+why)
		u.Message("MD01E", "APPROVAL REFUSED")
		return "", nil
	}
	s.audit("M05K2", appr.Username+" approved "+why)
	return appr.Username, nil
}

func (s *Session) changeLine(sale *store.Sale, invoice bool) error {
	i, err := s.askLine(sale)
	if err != nil || i < 0 {
		return err
	}
	l := &sale.Lines[i]
	labor := invoice && i == 0 && l.LC == "IV"
	f := &term.Form{UI: s.ui, Title: fmt.Sprintf("CHANGE LINE ITEM %d", i+1), Keys: "F3=EXIT  F12=ACCEPT", Fields: []*term.Field{
		{Label: "ITEM", Value: fmt.Sprintf("%06d %s", l.ItemNo, l.Description), ReadOnly: true},
		{Label: "QUANTITY", Width: 5, Kind: term.KindDigits, Required: true, Value: strconv.Itoa(l.Qty), ReadOnly: labor},
		{Label: "PRICE", Width: 10, Kind: term.KindMoney, Required: true, Value: strings.ReplaceAll(term.Money(l.PriceCents), ",", ""),
			Help: "CHANGING THE PRICE IS A PRICE OVERRIDE (PO) AND NEEDS A PO ENDORSEMENT"},
	}}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	qty, _ := strconv.Atoi(f.Get("QUANTITY"))
	if qty < 1 {
		s.ui.Message("V07E", "QUANTITY MUST BE 1 OR MORE (F9 VOIDS A LINE)")
		return nil
	}
	price, perr := term.ParseMoney(f.Get("PRICE"))
	if perr != nil {
		s.ui.Message("V02E", "INVALID AMOUNT")
		return nil
	}
	if price != l.PriceCents {
		why := fmt.Sprintf("PRICE OVERRIDE LINE %d %s TO %s", i+1, term.Money(l.PriceCents), term.Money(price))
		appr, err := s.keyTurn("PO", why)
		if err != nil || appr == "" {
			return err
		}
		l.PriceCents = price
		if !labor {
			l.LC = "PO"
		} else {
			l.Description = strings.TrimSuffix(l.Description, " ADJ") + " ADJ"
		}
	}
	l.Qty = qty
	return nil
}

func (s *Session) voidLine(sale *store.Sale, invoice bool) error {
	i, err := s.askLine(sale)
	if err != nil || i < 0 {
		return err
	}
	if invoice && i == 0 && sale.Lines[0].LC == "IV" {
		s.ui.Message("S02E", "THE LABOR LINE COMES FROM GLPI. USE F8 FOR A MANAGER ADJUSTMENT")
		return nil
	}
	sale.Lines = append(sale.Lines[:i], sale.Lines[i+1:]...)
	return nil
}

var tenderChoices = []term.Choice{{Code: "CASH"}, {Code: "CARD", Text: "CREDIT/DEBIT (PINPAD)"}, {Code: "CHECK"}}

// tender collects payment until the total is covered. Returns false if the
// person goes back to the order (only allowed before any card is charged).
func (s *Session) tender(sale *store.Sale, c *store.Customer, title string) (bool, error) {
	u := s.ui
	sale.Tenders = nil
	for {
		var paid int64
		cards := false
		for _, t := range sale.Tenders {
			paid += t.AmountCents - t.ChangeCents
			if t.Kind == "CARD" {
				cards = true
			}
		}
		due := sale.TotalCents - paid
		if due <= 0 {
			return true, nil
		}
		s.drawSale(sale, c, "TENDER")
		th := u.S.Theme()
		u.S.Put(18, 1, strings.Repeat(" ", 44), th.Normal)
		u.S.Put(18, 1, fmt.Sprintf("BALANCE DUE: %s", term.Money(due)), th.Title)
		if paid > 0 {
			u.S.Put(19, 1, fmt.Sprintf("PAID SO FAR: %s", term.Money(paid)), th.Label)
		}
		kind, k, err := u.DropDown(10, 20, "TENDER TYPE", tenderChoices, "CASH")
		if err != nil {
			return false, err
		}
		if !k.Is(term.KeyEnter) {
			if cards {
				u.Message("P08W", "A CARD WAS CHARGED. FINISH THE SALE")
				continue
			}
			sale.Tenders = nil
			return false, nil
		}
		amtS, k, err := u.Prompt(fmt.Sprintf("%s AMOUNT (ENTER = %s):", kind, term.Money(due)), 10, term.KindMoney)
		if err != nil {
			return false, err
		}
		if k.Is(term.KeyF3) {
			continue
		}
		amt := due
		if amtS != "" {
			if amt, err = term.ParseMoney(amtS); err != nil || amt <= 0 {
				u.Message("V02E", "INVALID AMOUNT")
				continue
			}
		}
		switch kind {
		case "CASH":
			t := store.Tender{Kind: "CASH", AmountCents: amt, Result: "ACCEPTED"}
			if amt > due {
				t.ChangeCents = amt - due
			}
			sale.Tenders = append(sale.Tenders, t)
			u.Message("D01I", "CASH DRAWER OPEN (SIMULATED UNTIL THE APG NETPRO IS WIRED)")
		case "CHECK":
			if amt > due {
				u.Message("P09E", "A CHECK CANNOT BE FOR MORE THAN THE BALANCE")
				continue
			}
			sale.Tenders = append(sale.Tenders, store.Tender{Kind: "CHECK", AmountCents: amt, Result: "ACCEPTED"})
		case "CARD":
			if amt > due {
				u.Message("P10E", "A CARD CANNOT BE CHARGED MORE THAN THE BALANCE")
				continue
			}
			if s.env == "PROD" {
				// Real Lane pinpads through Datacap come last; until then PROD takes no cards.
				u.Message("P01E", "SIMULATED READER REFUSED IN PROD. USE CASH OR CHECK")
				continue
			}
			outcome := ""
			if !s.reader.Auto {
				choices := make([]term.Choice, len(pay.Outcomes))
				for i, o := range pay.Outcomes {
					choices[i] = term.Choice{Code: o.Code, Text: o.Text}
				}
				var k term.Key
				outcome, k, err = u.DropDown(8, 18, "SIMULATED READER "+term.Money(amt), choices, "APPROVE")
				if err != nil {
					return false, err
				}
				if !k.Is(term.KeyEnter) {
					continue
				}
			}
			r, err := s.reader.Charge(amt, outcome)
			if errors.Is(err, pay.ErrRefusedInProd) {
				u.Message("P01E", "SIMULATED READER REFUSED IN PROD")
				continue
			}
			if err != nil {
				s.fail(err)
				continue
			}
			code, text, _ := strings.Cut(r.Message, " ")
			if r.ApprovedCents > 0 {
				sale.Tenders = append(sale.Tenders, store.Tender{Kind: "CARD", AmountCents: r.ApprovedCents,
					CardBrand: r.Brand, CardLast4: r.Last4, AuthCode: r.AuthCode, Result: string(r.Status), Simulated: true})
				sale.Simulated = true
			}
			s.audit("CARD-"+string(r.Status), fmt.Sprintf("%s %s", term.Money(amt), r.AuthCode))
			u.Message(code, text)
		}
	}
}

func (s *Session) finishSale(sale *store.Sale, c *store.Customer, job *jobCtx) error {
	u := s.ui
	if err := s.cfg.Store.SaveSale(s.ctx, sale); err != nil {
		s.fail(err)
		u.Pause("SALE NOT SAVED. TELL A MANAGER. PRESS ENTER")
		return nil
	}
	s.audit("SALE", fmt.Sprintf("%s %s", sale.DocNo, term.Money(sale.TotalCents)))
	where, err := s.printDoc(*sale, c, job)
	if err != nil {
		s.cfg.Log.Printf("print %s: %v", sale.DocNo, err)
		where = "PRINT FAILED - USE VIEW PAST ORDER TO REPRINT"
	}
	var change int64
	for _, t := range sale.Tenders {
		change += t.ChangeCents
	}
	s.drawSale(sale, c, sale.DocNo+" COMPLETE")
	th := u.S.Theme()
	u.S.ClearRows(6, 17)
	u.S.Put(8, 10, sale.DocNo, th.Title)
	u.S.Put(10, 10, fmt.Sprintf("TOTAL:      %12s", term.Money(sale.TotalCents)), th.Label)
	u.S.Put(12, 10, fmt.Sprintf("CHANGE DUE: %12s", term.Money(change)), th.Title)
	if job != nil {
		u.S.Put(14, 10, "WORK ORDER "+job.wo.No+" IS NOW PU (PICKED UP)", th.Label)
	}
	u.S.Put(16, 10, trunc("RECEIPT: "+where, 68), th.Label)
	u.Message("MD04I", "INFORMATION SAVED")
	_, err = u.Pause("PRESS ENTER FOR THE NEXT CUSTOMER")
	return err
}

// printDoc writes the 8.5x11 PDF. Until printers are wired it goes to the
// spool folder; the terminal's printer name is recorded for later.
func (s *Session) printDoc(sale store.Sale, c *store.Customer, job *jobCtx) (string, error) {
	// a reprint at another branch still shows the selling location (address,
	// manager, clock)
	loc := s.loc
	if sale.Location != "" && sale.Location != loc.Code {
		if l, err := s.cfg.Store.Location(s.ctx, sale.Location); err == nil {
			loc = l
		}
	}
	d := receipt.Doc{Company: s.cfg.Company, Location: loc, Customer: c, Sale: sale}
	// the operator who rang it up, even when someone else reprints it
	if rang, err := s.cfg.Store.User(s.ctx, sale.User); err == nil {
		d.Operator = rang.OperatorNo
	} else {
		s.cfg.Log.Printf("operator for %s: %v", sale.DocNo, err)
	}
	if mgr, err := s.cfg.Store.ManagerName(s.ctx, loc); err == nil {
		d.Manager = mgr
	} else {
		s.cfg.Log.Printf("manager name: %v", err)
	}
	if job != nil {
		d.WorkOrder, d.Ticket, d.LaborRate = &job.wo, &job.ticket, job.rate
	}
	return s.spool(sale.DocNo, receipt.Text(d))
}

// spool writes text pages as a PDF to the spool folder until printers are
// wired; returns the path.
func (s *Session) spool(name string, pages []receipt.Page) (string, error) {
	if err := os.MkdirAll(s.cfg.SpoolDir, 0o750); err != nil {
		return "", err
	}
	path := filepath.Join(s.cfg.SpoolDir, name+".pdf")
	fh, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return "", err
	}
	if err := receipt.WritePDF(fh, pages); err != nil {
		fh.Close()
		return "", err
	}
	return path, fh.Close()
}

func (s *Session) viewSale() error {
	u := s.ui
	v, k, err := u.Prompt("TC# OR INVOICE # (TC-######### / I-#########):", 12, term.KindUpper)
	if err != nil || k.Is(term.KeyF3) || v == "" {
		return err
	}
	sale, err := s.cfg.Store.Sale(s.ctx, v)
	if errors.Is(err, store.ErrNotFound) {
		u.Message("S03E", "NO TRANSACTION OR INVOICE WITH THAT NUMBER")
		return nil
	}
	if err != nil {
		s.fail(err)
		return nil
	}
	var c *store.Customer
	if sale.Account != "" {
		if cc, err := s.cfg.Store.Customer(s.ctx, sale.Account); err == nil {
			c = &cc
		}
	}
	for {
		s.drawSaleKeepKeys(&sale, c)
		u.Message("MD03I", fmt.Sprintf("%s %s %s BY %s", s.local(sale.CreatedAt).Format("01/02/06 15:04"), sale.Location, sale.Terminal, sale.User))
		k, err := u.Pause("F6 REPRINTS, F3 OR ENTER RETURNS")
		if err != nil {
			return err
		}
		if k.Is(term.KeyF6) {
			var job *jobCtx
			if sale.WONo != "" {
				if wo, err := s.cfg.Store.WorkOrder(s.ctx, sale.WONo); err == nil {
					if t, err := s.cfg.GLPI.Ticket(s.ctx, wo.GLPITicket); err == nil {
						job = &jobCtx{wo: wo, ticket: t, rate: s.laborRate(wo.LaborItem)}
					}
				}
			}
			where, err := s.printDoc(sale, c, job)
			if err != nil {
				s.fail(err)
				continue
			}
			s.audit("REPRINT", sale.DocNo)
			u.Message("MD04I", trunc("REPRINTED TO "+where, 70))
			continue
		}
		return nil
	}
}

func (s *Session) drawSaleKeepKeys(sale *store.Sale, c *store.Customer) {
	// drawSale calls Begin; redraw then restore the read-only key line.
	title := sale.DocNo + " READ ONLY"
	s.drawSale(sale, c, title)
	th := s.ui.S.Theme()
	k := "F3=EXIT  F6=REPRINT"
	s.ui.S.Put(term.RowKeys, 1, k+strings.Repeat(" ", term.Cols-len(k)), th.Keys)
	if len(sale.Tenders) > 0 {
		t := sale.Tenders[0]
		s.ui.S.Put(18, 1, trunc(fmt.Sprintf("PAID: %s %s %s", t.Kind, t.CardBrand, t.AuthCode), 44), th.Label)
	}
}

// pickup closes a ready work order with a job invoice.
func (s *Session) pickup() error {
	u := s.ui
	v, k, err := u.Prompt("WORK ORDER # FOR PICKUP:", 12, term.KindUpper)
	if err != nil || k.Is(term.KeyF3) || v == "" {
		return err
	}
	if !strings.HasPrefix(v, "WO-") {
		v = "WO-" + v
	}
	wo, err := s.cfg.Store.WorkOrder(s.ctx, v)
	if errors.Is(err, store.ErrNotFound) {
		u.Message("W02E", "WORK ORDER NOT FOUND")
		return nil
	}
	if err != nil {
		s.fail(err)
		return nil
	}
	if wo.Status != "RP" {
		u.Message("W08E", fmt.Sprintf("NOT READY FOR PICKUP (STATUS %s %s)", wo.Status, store.WOStatusText(wo.Status)))
		return nil
	}
	t, err := s.cfg.GLPI.Ticket(s.ctx, wo.GLPITicket)
	if err != nil {
		u.Message("G03E", "CANNOT READ GLPI TICKET")
		return nil
	}
	if !t.Solved() {
		u.Message("G05E", fmt.Sprintf("GLPI TICKET %d IS NOT SOLVED. THE TECH MUST SOLVE IT FIRST", t.ID))
		return nil
	}
	ok, err := u.Confirm("RELEASE AND RECEIPT (RR) SIGNED ON PAPER AND SCANNED?")
	if err != nil {
		return err
	}
	if !ok {
		u.Message("W05E", "GET THE RELEASE AND RECEIPT SIGNED FIRST")
		return nil
	}
	s.audit("WO-RR", wo.No+" RR SIGNED - PAPER")
	c, err := s.cfg.Store.Customer(s.ctx, wo.Account)
	if err != nil {
		s.fail(err)
		return nil
	}
	return s.newSale("INVOICE", &c, &jobCtx{wo: wo, ticket: t, rate: s.laborRate(wo.LaborItem)})
}
