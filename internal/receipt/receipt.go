// Package receipt prints Transaction Receipts and Job Invoices on 8.5x11
// paper (PDF), laid out after the 2018 sample documents.
package receipt

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

type Doc struct {
	Company  string // STRATFORD TECHNOLOGY
	Location store.Location
	Customer *store.Customer // nil = walk-in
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

// Write renders the document as PDF.
func Write(w io.Writer, d Doc) error {
	pdf := fpdf.New("P", "pt", "Letter", "")
	pdf.SetMargins(40, 40, 40)
	pdf.SetAutoPageBreak(true, 50)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetFooterFunc(func() {
		pdf.SetY(-35)
		pdf.SetFont("Helvetica", "", 7)
		pdf.CellFormat(0, 10, tr(fmt.Sprintf("%s  |  %s  |  PAGE %d", d.Sale.DocNo, d.Sale.Env, pdf.PageNo())), "", 0, "C", false, 0, "")
	})
	pdf.AddPage()
	header(pdf, d)
	if d.Sale.DocKind == "INVOICE" {
		invoiceBody(pdf, d)
	} else {
		transactionBody(pdf, d)
	}
	totals(pdf, d)
	tenders(pdf, d)
	if d.Sale.Simulated {
		stamp(pdf)
	}
	thanks(pdf, d)
	if d.Ticket != nil {
		workLog(pdf, d)
	}
	return pdf.Output(w)
}

func header(pdf *fpdf.Fpdf, d Doc) {
	l := d.Location
	pdf.SetTextColor(0, 0, 90) // navy, the organization color
	pdf.SetFont("Helvetica", "B", 18)
	pdf.CellFormat(0, 22, d.Company, "", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFont("Helvetica", "", 9)
	branch := strings.TrimPrefix(strings.TrimPrefix(l.Code, "B"), "S")
	// 2018 sample: "Branch Manager: Garrison Harris" under the company name.
	mgr := titleCase(d.Manager)
	if mgr == "" {
		mgr = "Not Assigned"
	}
	pdf.CellFormat(0, 12, fmt.Sprintf("%s Manager: %s", kindWord(l.Kind), mgr), "", 1, "L", false, 0, "")
	line := fmt.Sprintf("%s: %s - Phone: %s", kindWord(l.Kind), branch, phone(l.Phone))
	pdf.CellFormat(0, 12, line, "", 1, "L", false, 0, "")
	addr := strings.TrimSpace(fmt.Sprintf("%s, %s, %s %s", l.Address1, l.City, l.State, l.Zip))
	pdf.CellFormat(0, 12, strings.TrimLeft(addr, ", "), "", 1, "L", false, 0, "")
	pdf.Ln(6)
	pdf.SetDrawColor(0, 0, 90)
	pdf.SetLineWidth(1.5)
	pdf.Line(40, pdf.GetY(), 572, pdf.GetY())
	pdf.Ln(10)

	title := "TRANSACTION RECEIPT"
	if d.Sale.DocKind == "INVOICE" {
		title = "JOB INVOICE"
	}
	pdf.SetFont("Helvetica", "B", 14)
	pdf.CellFormat(0, 18, title, "", 1, "L", false, 0, "")
	pdf.SetFont("Courier", "", 10)
	acct, name := "WALK-IN", "CUSTOMER"
	if d.Customer != nil {
		acct, name = d.Customer.Account, d.Customer.ReceiptName()
	}
	pdf.CellFormat(260, 13, acct, "", 0, "L", false, 0, "")
	pdf.CellFormat(0, 13, d.Sale.DocNo, "", 1, "R", false, 0, "")
	pdf.CellFormat(260, 13, name, "", 0, "L", false, 0, "")
	pdf.CellFormat(0, 13, fmt.Sprintf("OPERATOR: %04d", d.Operator), "", 1, "R", false, 0, "")
	// the location's own clock, not the server's
	zone := d.Location.Zone()
	t := d.Sale.CreatedAt
	if t.IsZero() {
		t = time.Now()
	}
	t = t.In(zone)
	// 2018 transaction line: date | time | location | terminal | operator
	pdf.CellFormat(0, 13, fmt.Sprintf("%s | %s | %s | %s | %04d", t.Format("01/02/2006"), t.Format("15:04"),
		d.Sale.Location, d.Sale.Terminal, d.Operator), "", 1, "L", false, 0, "")
	if d.WorkOrder != nil {
		w := d.WorkOrder
		pdf.CellFormat(0, 13, fmt.Sprintf("WORK ORDER %s | GLPI TICKET %d", w.No, w.GLPITicket), "", 1, "L", false, 0, "")
		pdf.CellFormat(0, 13, fmt.Sprintf("DEVICE: %s  S/N: %s", w.Device, w.Serial), "", 1, "L", false, 0, "")
	}
	pdf.Ln(8)
}

func kindWord(k string) string {
	switch k {
	case "BRANCH":
		return "Branch"
	case "SERVICE":
		return "Service Center"
	case "HUB":
		return "Hub"
	}
	return "Home Office"
}

var cols = []struct {
	title string
	w     float64
	align string
}{
	{"LC", 26, "L"}, {"ITEM", 52, "L"}, {"DESCRIPTION", 236, "L"}, {"QTY", 34, "R"}, {"TAX", 32, "C"},
	{"PRICE", 76, "R"}, {"TOTAL", 76, "R"},
}

func tableHead(pdf *fpdf.Fpdf) {
	pdf.SetFont("Helvetica", "B", 9)
	pdf.SetFillColor(0, 0, 90)
	pdf.SetTextColor(255, 255, 255)
	for _, c := range cols {
		pdf.CellFormat(c.w, 16, c.title, "", 0, c.align, true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetTextColor(0, 0, 0)
}

func lines(pdf *fpdf.Fpdf, d Doc) {
	tableHead(pdf)
	pdf.SetFont("Courier", "", 9)
	for i, l := range d.Sale.Lines {
		if i%2 == 1 {
			pdf.SetFillColor(235, 238, 248)
		} else {
			pdf.SetFillColor(255, 255, 255)
		}
		tax := "N"
		if l.Tax == "T1" {
			tax = "T"
		}
		vals := []string{l.LC, fmt.Sprintf("%06d", l.ItemNo), l.Description, fmt.Sprint(l.Qty), tax, money(l.PriceCents), money(l.TotalCents)}
		// description may wrap; measure it
		descLines := pdf.SplitText(vals[2], cols[2].w-4)
		h := float64(len(descLines)) * 12
		if h < 14 {
			h = 14
		}
		x, y := pdf.GetX(), pdf.GetY()
		for j, c := range cols {
			if j == 2 {
				pdf.MultiCell(c.w, 12, vals[j], "", c.align, true)
				pdf.SetXY(x+sumW(j+1), y)
				continue
			}
			pdf.CellFormat(c.w, h, vals[j], "", 0, c.align, true, 0, "")
		}
		pdf.SetXY(x, y+h)
	}
	pdf.Ln(6)
}

func sumW(n int) float64 {
	s := 0.0
	for i := 0; i < n; i++ {
		s += cols[i].w
	}
	return s
}

func transactionBody(pdf *fpdf.Fpdf, d Doc) { lines(pdf, d) }

func invoiceBody(pdf *fpdf.Fpdf, d Doc) {
	pdf.SetFont("Helvetica", "B", 8)
	heads := []string{"--ENTRY DATE--", "--TERMS--", "--WORK ORDER--", "--GLPI TICKET--"}
	zone := d.Location.Zone()
	vals := []string{d.Sale.CreatedAt.In(zone).Format("01/02/2006"), "PAID AT PICKUP", "", ""}
	if d.WorkOrder != nil {
		vals[0] = d.WorkOrder.CreatedAt.In(zone).Format("01/02/2006")
		vals[2] = d.WorkOrder.No
		vals[3] = fmt.Sprint(d.WorkOrder.GLPITicket)
	}
	for _, h := range heads {
		pdf.CellFormat(133, 12, h, "", 0, "C", false, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetFont("Courier", "", 9)
	for _, v := range vals {
		pdf.CellFormat(133, 12, v, "", 0, "C", false, 0, "")
	}
	pdf.Ln(18)
	lines(pdf, d)
}

func totals(pdf *fpdf.Fpdf, d Doc) {
	s := d.Sale
	row := func(label, val string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		pdf.SetFont("Helvetica", style, 10)
		pdf.CellFormat(400, 14, label, "", 0, "R", false, 0, "")
		pdf.SetFont("Courier", style, 10)
		pdf.CellFormat(0, 14, val, "", 1, "R", false, 0, "")
	}
	row("SUBTOTAL:", money(s.SubtotalCents), false)
	row(fmt.Sprintf("TAX 1 (%s%%):", rate(s.TaxRateBP)), money(s.TaxCents), false)
	row("TOTAL:", money(s.TotalCents), true)
}

func rate(bp int) string {
	s := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	return s
}

func tenders(pdf *fpdf.Fpdf, d Doc) {
	var change int64
	for _, t := range d.Sale.Tenders {
		label := t.Kind
		if t.Kind == "CARD" {
			label = fmt.Sprintf("%s CARD ****%s AUTH %s", t.CardBrand, t.CardLast4, t.AuthCode)
		}
		pdf.SetFont("Helvetica", "", 10)
		pdf.CellFormat(400, 14, label+" PAYMENT:", "", 0, "R", false, 0, "")
		pdf.SetFont("Courier", "", 10)
		pdf.CellFormat(0, 14, money(t.AmountCents), "", 1, "R", false, 0, "")
		change += t.ChangeCents
	}
	if len(d.Sale.Tenders) > 0 {
		pdf.SetFont("Helvetica", "", 10)
		pdf.CellFormat(400, 14, "CHANGE DUE:", "", 0, "R", false, 0, "")
		pdf.SetFont("Courier", "", 10)
		pdf.CellFormat(0, 14, money(change), "", 1, "R", false, 0, "")
	}
	pdf.Ln(8)
}

func stamp(pdf *fpdf.Fpdf) {
	pdf.SetFont("Helvetica", "B", 14)
	pdf.SetTextColor(200, 0, 0)
	pdf.CellFormat(0, 22, simStamp, "1", 1, "C", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	pdf.Ln(8)
}

func thanks(pdf *fpdf.Fpdf, d Doc) {
	pdf.SetFont("Helvetica", "", 9)
	msg := fmt.Sprintf("We thank you for your business. If you have questions, please call %s at %s. "+
		"Please choose %s again for all your technology needs. Thank you.",
		d.Location.Name, phone(d.Location.Phone), titleCase(d.Company))
	if d.Ticket != nil {
		msg += " Your work log is on the next page: every minute we charged for is listed."
	}
	pdf.MultiCell(0, 12, msg, "", "L", false)
}

func titleCase(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		r := []rune(w)
		words[i] = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	return strings.Join(words, " ")
}

// workLog prints every timed GLPI task: tech, date, exact minutes, notes.
// Only internal notes without time stay off the page.
func workLog(pdf *fpdf.Fpdf, d Doc) {
	t := d.Ticket
	pdf.AddPage()
	pdf.SetTextColor(0, 0, 90)
	pdf.SetFont("Helvetica", "B", 16)
	pdf.CellFormat(0, 20, "WORK LOG", "", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFont("Courier", "", 10)
	pdf.CellFormat(0, 13, fmt.Sprintf("%s | WORK ORDER %s | GLPI TICKET %d", d.Sale.DocNo, d.WorkOrder.No, t.ID), "", 1, "L", false, 0, "")
	pdf.Ln(8)
	pdf.SetFont("Helvetica", "B", 9)
	pdf.SetFillColor(0, 0, 90)
	pdf.SetTextColor(255, 255, 255)
	pdf.CellFormat(70, 16, "DATE", "", 0, "L", true, 0, "")
	pdf.CellFormat(60, 16, "TECH", "", 0, "L", true, 0, "")
	pdf.CellFormat(70, 16, "TIME", "", 0, "R", true, 0, "")
	pdf.CellFormat(0, 16, "  WORK DONE", "", 1, "L", true, 0, "")
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFont("Courier", "", 9)
	for _, k := range t.TimedTasks() {
		y := pdf.GetY()
		pdf.CellFormat(70, 13, k.Date.In(d.Location.Zone()).Format("01/02/2006"), "", 0, "L", false, 0, "")
		pdf.CellFormat(60, 13, k.Tech, "", 0, "L", false, 0, "")
		pdf.CellFormat(70, 13, glpi.Duration(k.Minutes), "", 0, "R", false, 0, "")
		pdf.SetXY(240, y)
		pdf.MultiCell(0, 13, "  "+strings.ToUpper(k.Content), "", "L", false)
	}
	pdf.Ln(6)
	mins := t.TotalMinutes()
	pdf.SetFont("Helvetica", "B", 10)
	pdf.CellFormat(0, 14, fmt.Sprintf("TOTAL TIME: %s (%d MINUTES, NOT ROUNDED)", glpi.Duration(mins), mins), "", 1, "L", false, 0, "")
	pdf.CellFormat(0, 14, fmt.Sprintf("LABOR: %d MIN x %s/HR / 60 = %s", mins, money(d.LaborRate), money(glpi.LaborCents(mins, d.LaborRate))), "", 1, "L", false, 0, "")
}
