package receipt

import (
	"fmt"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/store"
)

// The five customer signature forms from the "SCIS test forms" document,
// version TEST-1. The wording is generic placeholder text, not legal advice;
// a lawyer must write or review the real versions before launch.
const FormVersion = "TEST-1"

var FormNames = map[string]string{
	"SA": "SERVICE AUTHORIZATION",
	"EC": "ESTIMATE CHANGE APPROVAL",
	"DW": "DATA WORK WAIVER",
	"RR": "RELEASE AND RECEIPT",
	"QA": "QUOTE ACCEPTANCE",
}

// FormCodes in the order they're offered.
var FormCodes = []string{"SA", "EC", "DW", "RR", "QA"}

type FormData struct {
	Company   string
	Location  store.Location
	Manager   string
	Customer  store.Customer
	WorkOrder *store.WorkOrder // SA, EC, DW, RR
	Operator  int
	Env       string
	When      time.Time
	// Filled in by SCIS from settings (test values for now)
	DiagFeeCents  int64  // item 022 price as placeholder
	UnclaimedDays int    // 90
	Warranty      string // 30 DAYS PARTS AND LABOR
	InvoiceNo     string // RR, when known
	NewTotalCents int64  // EC, when known
}

const blank = "________"

// FormText lays out one signature form as a single page with its barcode.
func FormText(code string, d FormData) (Page, error) {
	title, ok := FormNames[code]
	if !ok {
		return Page{}, fmt.Errorf("unknown form %q", code)
	}
	zone := d.Location.Zone()
	when := d.When
	if when.IsZero() {
		when = time.Now()
	}
	date := when.In(zone).Format("01/02/2006")
	c := d.Customer
	name := strings.ToUpper(c.ReceiptName())
	woNo, ticket, device, serial, problem, estimate := blank, blank, blank, blank, blank, blank
	if w := d.WorkOrder; w != nil {
		woNo, ticket, device, serial, problem = w.No, fmt.Sprint(w.GLPITicket), w.Device, or(w.Serial, "NONE"), w.Problem
		estimate = money(w.EstimateCents)
	}
	formID := fmt.Sprintf("FORM %s-%s", code, FormVersion)
	barcode := code + "-" + strings.TrimPrefix(woNo, "WO-")
	if code == "QA" {
		acct := strings.TrimPrefix(c.Account, "B-01-")
		if len(acct) > 9 {
			acct = acct[:9]
		}
		barcode = "QA-" + acct
	}

	lines := letterhead(d.Company, d.Location, d.Manager, title)
	lines = append(lines, lr("", "SAMPLE FORM - FOR TESTING ONLY"), "")

	sig := func(label string) []string {
		return []string{"", fmt.Sprintf("%-20s ______________________________   DATE ____________", label)}
	}
	item := func(n, first string, rest ...string) []string {
		out := []string{"____ " + n + first}
		for _, r := range rest {
			out = append(out, "        "+r)
		}
		return out
	}
	add := func(ls ...[]string) {
		for _, l := range ls {
			lines = append(lines, l...)
		}
	}

	switch code {
	case "SA":
		lines = append(lines,
			lr(fmt.Sprintf("WORK ORDER %s     GLPI #%s     DATE %s", woNo, ticket, date), formID),
			fmt.Sprintf("CUSTOMER  %s  %s   PHONE %s", name, c.Account, phone(c.Phone)),
			fmt.Sprintf("DEVICE    %s   SERIAL %s", device, serial),
			"ACCESSORIES ______________________________________________________________",
			fmt.Sprintf("PROBLEM   %s", problem),
			"CONDITION AT DROP-OFF ____________________________________________________",
			"",
		)
		add(
			item("1. ", "ESTIMATE. I authorize diagnosis and repair up to "+estimate+".",
				"Stratford Technology will contact me before going over that amount."),
			item("2. ", "DIAGNOSTIC FEE. If I decline the repair, I will pay the diagnostic",
				"fee of "+money(d.DiagFeeCents)+"."),
			item("3. ", "DATA. Repairs can cause data loss. I am responsible for backing up my",
				"data. Stratford Technology is not responsible for lost data."),
			item("4. ", "CONDITION. The condition noted above is accurate. Stratford Technology",
				"is not responsible for problems that existed before drop-off."),
			item("5. ", "ACCESS. I allow technicians to sign in to and use my device and its",
				"data only as needed to perform this repair."),
			item("6. ", fmt.Sprintf("UNCLAIMED DEVICES. If I do not pick up my device within %d days", d.UnclaimedDays),
				"after being notified it is ready, it may be treated as abandoned."),
			sig("CUSTOMER SIGNATURE"),
		)
	case "EC":
		newTotal := "$__________"
		if d.NewTotalCents > 0 {
			newTotal = money(d.NewTotalCents)
		}
		lines = append(lines,
			lr(fmt.Sprintf("WORK ORDER %s     GLPI #%s     DATE %s", woNo, ticket, date), formID),
			fmt.Sprintf("CUSTOMER  %s  %s", name, c.Account),
			"",
			"ORIGINAL ESTIMATE LIMIT ........ "+estimate,
			"NEW ESTIMATED TOTAL ............ "+newTotal,
			"REASON ......................... ________________________________________",
			"",
			"____ I approve the new estimated total and authorize the work to continue.",
			"____ I decline. Please stop work. I understand the diagnostic fee of",
			"     "+money(d.DiagFeeCents)+" still applies.",
		)
		add(sig("CUSTOMER SIGNATURE"))
		lines = append(lines, "",
			"PHONE APPROVAL (ASSOCIATE USE)  APPROVED BY ____________  AT ______________",
			fmt.Sprintf("                                ON ________ ______  BY OPERATOR %04d", d.Operator),
		)
	case "DW":
		lines = append(lines,
			lr(fmt.Sprintf("WORK ORDER %s     GLPI #%s     DATE %s", woNo, ticket, date), formID),
			fmt.Sprintf("CUSTOMER  %s  %s", name, c.Account),
			fmt.Sprintf("DEVICE    %s  %s", device, serial),
			"WORK      [ ] DATA RECOVERY   [ ] OS RELOAD   [ ] BOTH",
			"",
		)
		add(
			item("1. ", "I understand this work may erase or fail to recover some or all of",
				"the data on my device."),
			item("2. ", "I have backed up any data I need, or I accept the risk of losing it."),
			item("3. ", "Recovered data will be returned on: ______________. Data not listed",
				"below will not be kept by Stratford Technology after pickup.",
				"FOLDERS/FILES TO RECOVER: _______________________________________"),
			item("4. ", "Software I will need to reinstall (licenses, product keys) is my",
				"responsibility."),
			sig("CUSTOMER SIGNATURE"),
		)
	case "RR":
		inv := or(d.InvoiceNo, blank)
		lines = append(lines,
			lr(fmt.Sprintf("WORK ORDER %s   INVOICE %s   DATE %s", woNo, inv, date), formID),
			fmt.Sprintf("CUSTOMER  %s  %s", name, c.Account),
			fmt.Sprintf("DEVICE    %s  %s", device, serial),
			"RETURNED ACCESSORIES _____________________________________________________",
			"",
		)
		add(
			item("1. ", "I received my device and the accessories listed above."),
			item("2. ", "I was shown that the device powers on and the reported problem was",
				"addressed, or I was told why it could not be."),
			item("3. ", "I received the invoice and work log. Repair warranty:",
				strings.ToUpper(d.Warranty)+" from today."),
		)
		lines = append(lines, "",
			"PICKED UP BY ______________________   ID CHECKED [ ] YES  [ ] NO",
			"(IF NOT THE CUSTOMER: AUTHORIZED BY ____________________ ON ____________)",
		)
		add(sig("SIGNATURE"))
	case "QA":
		lines = append(lines,
			lr(fmt.Sprintf("QUOTE ____________   DATE %s   VALID UNTIL ________", date), formID),
			fmt.Sprintf("BUSINESS  %s  %s", strings.ToUpper(c.Business), c.Account),
			"SIGNER    ______________________________  USER ______",
			"",
			"QUOTED TOTAL $__________   TERMS ________   (LINE DETAIL ON ATTACHED QUOTATION)",
			"",
		)
		add(
			item("1. ", "I am authorized to approve purchases for this business."),
			item("2. ", "I accept the attached quotation, its total and its payment terms."),
			item("3. ", "Work or delivery will be scheduled after this acceptance is received."),
			sig("AUTHORIZED SIGNATURE"),
		)
		lines = append(lines, "PRINTED NAME / TITLE ______________________________")
	}
	lines = append(lines, "", "", "", "")
	barLine := len(lines)
	lines = append(lines,
		lr(fmt.Sprintf("OPERATOR %04d", d.Operator), "*"+barcode+"*"),
		rule('='),
		"",
		"SAMPLE WORDING FOR TESTING. NOT LEGAL ADVICE. A LAWYER MUST REVIEW BEFORE USE.",
	)
	pages := paginate(lines, func(p, of int) string {
		return fmt.Sprintf("%s | %s | %s", formID, barcode, d.Env)
	})
	if len(pages) != 1 {
		return Page{}, fmt.Errorf("form %s ran past one page", code)
	}
	pg := pages[0]
	pg.Barcode, pg.BarcodeLine = barcode, barLine
	return pg, nil
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
