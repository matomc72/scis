// Package receipt prints SCIS paper: Transaction Receipts, Job Invoices with
// their Work Log, and the signature forms, as plain ASCII text on 8.5x11
// (see paper.go), laid out after the 2018 sample documents.
package receipt

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

type Doc struct {
	Company  string // STRATFORD TECHNOLOGY
	Location store.Location
	Customer *store.Customer // always set: no walk-ins
	Sale     store.Sale
	// Operator is the operator number of who rang it up. Receipts never
	// print the associate's name or logon ID, to protect the associate
	// (owner, 2026-12-31).
	Operator int
	Manager  string // location manager's full name (store.ManagerName)
	// Job invoices only:
	WorkOrder *store.WorkOrder
	Ticket    *glpi.Ticket
	LaborRate int64 // cents per hour
}

const simStamp = "*** SIMULATED - NOT A REAL PAYMENT ***"

func phone(p string) string {
	if len(p) == 10 {
		return p[0:3] + "-" + p[3:6] + "-" + p[6:]
	}
	return p
}

func money(c int64) string {
	s := term.Money(c)
	if strings.HasSuffix(s, "-") {
		return "-$" + strings.TrimSuffix(s, "-")
	}
	return "$" + s
}

func kindWord(k string) string {
	switch k {
	case "BRANCH":
		return "BRANCH"
	case "SERVICE":
		return "SERVICE CENTER"
	case "HUB":
		return "HUB"
	}
	return "HOME OFFICE"
}

func locNumber(l store.Location) string {
	return strings.TrimLeft(l.Code, "BSH")
}

// letterhead is the top of every printout: company, manager, location.
func letterhead(company string, l store.Location, manager, title string) []string {
	mgr := strings.ToUpper(manager)
	if mgr == "" {
		mgr = "NOT ASSIGNED"
	}
	addr := strings.TrimLeft(strings.TrimSpace(fmt.Sprintf("%s, %s, %s %s", l.Address1, l.City, l.State, l.Zip)), ", ")
	return append([]string{
		rule('='),
		boldMark + strings.ToUpper(company),
		fmt.Sprintf("%s MANAGER: %s", kindWord(l.Kind), mgr),
		fmt.Sprintf("%s: %s - PHONE: %s", kindWord(l.Kind), locNumber(l), phone(l.Phone)),
		addr,
	}, titleBand(title)...)
}

// Lines for the item table: 79 columns.
//
//	LC ITEM   DESCRIPTION                         QTY TAX       PRICE        TOTAL
const lineFmt = "%-2s %-6s %-35s %3s %3s %11s %12s"

func itemLines(s store.Sale) []string {
	out := []string{
		fmt.Sprintf(lineFmt, "LC", "ITEM", "DESCRIPTION", "QTY", "TAX", "PRICE", "TOTAL"),
		fmt.Sprintf(lineFmt, "--", "------", strings.Repeat("-", 35), "---", "---", strings.Repeat("-", 11), strings.Repeat("-", 12)),
	}
	for _, l := range s.Lines {
		tax := "N"
		if l.Tax == "T1" {
			tax = "T"
		}
		desc := wrap(ASCII(l.Description), 35)
		out = append(out, fmt.Sprintf(lineFmt, l.LC, fmt.Sprintf("%06d", l.ItemNo), desc[0], fmt.Sprint(l.Qty), tax,
			money(l.PriceCents), money(l.TotalCents)))
		for _, more := range desc[1:] {
			out = append(out, strings.Repeat(" ", 10)+more)
		}
	}
	return out
}

func total(label, val string) string {
	return fmt.Sprintf("%66s %13s", label, val)
}

// Text lays out a receipt or job invoice (and its work log) as pages.
func Text(d Doc) []Page {
	s := d.Sale
	zone := d.Location.Zone()
	t := s.CreatedAt
	if t.IsZero() {
		t = time.Now()
	}
	t = t.In(zone)
	title := "TRANSACTION RECEIPT"
	if s.DocKind == "INVOICE" {
		title = "JOB INVOICE"
	}
	acct, name := "NO ACCOUNT", ""
	if d.Customer != nil {
		acct, name = d.Customer.Account, strings.ToUpper(d.Customer.ReceiptName())
	}
	if d.Customer != nil && d.Customer.IsGeneric() {
		acct = ""
	}
	lines := letterhead(d.Company, d.Location, d.Manager, title)
	lines = append(lines,
		lr(acct, s.DocNo),
		lr(name, fmt.Sprintf("OPERATOR: %04d", d.Operator)),
		// 2018 transaction line: date | time | location | terminal | operator
		fmt.Sprintf("%s | %s | %s | %s | %04d", t.Format("01/02/2006"), t.Format("15:04"), s.Location, s.Terminal, d.Operator),
	)
	// generic accounts: no account number and no override note on the
	// customer's paper; the approver is kept on the sale record
	if d.WorkOrder != nil {
		w := d.WorkOrder
		lines = append(lines,
			fmt.Sprintf("WORK ORDER %s | GLPI TICKET %d | CHECKED IN %s", w.No, w.GLPITicket, w.CreatedAt.In(zone).Format("01/02/2006")),
			fmt.Sprintf("DEVICE: %s   S/N: %s", w.Device, w.Serial),
			"TERMS: PAID AT PICKUP",
		)
	}
	lines = append(lines, rule('-'))
	lines = append(lines, itemLines(s)...)
	lines = append(lines, rule('-'),
		total("SUBTOTAL:", money(s.SubtotalCents)),
		total(fmt.Sprintf("TAX 1 (%d.%02d%%):", s.TaxRateBP/100, s.TaxRateBP%100), money(s.TaxCents)),
		total("TOTAL:", money(s.TotalCents)),
	)
	var change int64
	for _, tn := range s.Tenders {
		label := tn.Kind + " PAYMENT:"
		if tn.Kind == "CARD" {
			label = fmt.Sprintf("%s ****%s AUTH %s:", tn.CardBrand, tn.CardLast4, tn.AuthCode)
		}
		lines = append(lines, total(label, money(tn.AmountCents)))
		change += tn.ChangeCents
	}
	if len(s.Tenders) > 0 {
		lines = append(lines, total("CHANGE DUE:", money(change)))
	}
	lines = append(lines, "")
	if s.Simulated {
		stamp := "*** SIMULATED - NOT A REAL PAYMENT ***"
		box := "+" + strings.Repeat("-", len(stamp)+4) + "+"
		lines = append(lines, center(box), center("|  "+stamp+"  |"), center(box), "")
	}
	msg := fmt.Sprintf("WE THANK YOU FOR YOUR BUSINESS. IF YOU HAVE QUESTIONS, PLEASE CALL %s AT %s. "+
		"PLEASE CHOOSE %s AGAIN FOR ALL YOUR TECHNOLOGY NEEDS. THANK YOU.",
		d.Location.Name, phone(d.Location.Phone), strings.ToUpper(d.Company))
	if d.Ticket != nil {
		msg += " YOUR WORK LOG IS ON THE NEXT PAGE: EVERY MINUTE WE CHARGED FOR IS LISTED."
	}
	lines = append(lines, wrap(msg, PageCols)...)
	lines = append(lines, rule('='))

	footer := func(doc string) func(int, int) string {
		return func(p, of int) string { return fmt.Sprintf("%s | %s | PAGE %d OF %d", doc, s.Env, p, of) }
	}
	pages := paginate(lines, footer(s.DocNo))
	if d.Ticket != nil {
		wl := workLog(d)
		pages = append(pages, paginate(wl, footer(s.DocNo+" WORK LOG"))...)
	}
	return pages
}

// workLog lists every timed GLPI task: date, tech, exact time, work done.
// Only internal notes without time stay off the page.
func workLog(d Doc) []string {
	t := d.Ticket
	zone := d.Location.Zone()
	lines := letterhead(d.Company, d.Location, d.Manager, "WORK LOG")
	lines = append(lines,
		fmt.Sprintf("%s | WORK ORDER %s | GLPI TICKET %d", d.Sale.DocNo, d.WorkOrder.No, t.ID),
		rule('-'),
		fmt.Sprintf("%-10s %-8s %11s  %s", "DATE", "TECH", "TIME", "WORK DONE"),
		fmt.Sprintf("%-10s %-8s %11s  %s", "----------", "--------", "-----------", strings.Repeat("-", 46)),
	)
	for _, k := range t.TimedTasks() {
		text := wrap(strings.ToUpper(ASCII(k.Content)), 46)
		lines = append(lines, fmt.Sprintf("%-10s %-8s %11s  %s", k.Date.In(zone).Format("01/02/2006"), pad(k.Tech, 8),
			glpi.Duration(k.Minutes), text[0]))
		for _, more := range text[1:] {
			lines = append(lines, strings.Repeat(" ", 33)+more)
		}
	}
	mins := t.TotalMinutes()
	lines = append(lines, rule('-'),
		fmt.Sprintf("TOTAL TIME: %s (%d MINUTES, NOT ROUNDED)", glpi.Duration(mins), mins),
		fmt.Sprintf("LABOR: %d MIN x %s/HR / 60 = %s", mins, money(d.LaborRate), money(glpi.LaborCents(mins, d.LaborRate))),
		rule('='),
	)
	return lines
}

// Write renders a receipt or job invoice as PDF.
func Write(w io.Writer, d Doc) error { return WritePDF(w, Text(d)) }
