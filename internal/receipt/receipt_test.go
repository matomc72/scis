package receipt

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/store"
)

func checkPages(t *testing.T, name string, pages []Page) {
	t.Helper()
	for pi, p := range pages {
		if len(p.Lines) != PageLines {
			t.Errorf("%s page %d: %d lines, want %d", name, pi+1, len(p.Lines), PageLines)
		}
		for li, l := range p.Lines {
			if len(l) > PageCols {
				t.Errorf("%s page %d line %d is %d columns: %q", name, pi+1, li+1, len(l), l)
			}
			for _, r := range l {
				if r < 0x20 || r > 0x7e {
					t.Errorf("%s page %d line %d has non-ASCII %q", name, pi+1, li+1, r)
				}
			}
		}
	}
}

func sample() Doc {
	loc := store.Location{Code: "B999", Kind: "BRANCH", Name: "TESTING BRANCH", Address1: "2500 STRATFORD BLVD",
		City: "PAINESVILLE", State: "OH", Zip: "44077", Phone: "4405555555", TimeZone: "America/New_York"}
	cust := &store.Customer{Account: "C-01-123456789", Kind: "C", FirstName: "JOSÉ", LastName: "O’BRIEN"}
	wo := &store.WorkOrder{No: "WO-123456789", GLPITicket: 12344, Device: "DELL OPTIPLEX 3040", Serial: "ABC123",
		EstimateCents: 15000, CreatedAt: time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)}
	tk := &glpi.Ticket{ID: 12344, Status: "SOLVED", Tasks: []glpi.Task{
		{Tech: "TECH01", Minutes: 60, Content: "DIAGNOSED DEVICE, RAN HARDWARE TESTS AND A VERY LONG NOTE THAT HAS TO WRAP ONTO A SECOND LINE OF THE WORK LOG", Date: wo.CreatedAt},
		{Tech: "TECH01", Minutes: 21, Content: "COMPLETED REPAIR", Date: wo.CreatedAt},
	}}
	sale := store.Sale{DocNo: "I-123456789", DocKind: "INVOICE", Location: "B999", Terminal: "B999-REG01", TaxRateBP: 725,
		Env: "DEVT", Simulated: true, CreatedAt: time.Date(2026, 12, 31, 2, 23, 0, 0, time.UTC),
		Lines: []store.SaleLine{
			{LC: "IV", ItemNo: 17, Description: "LABOR 1 HR 21 MIN @ 60.00/HR (GLPI 12344)", Qty: 1, Tax: "N", PriceCents: 8100},
			{ItemNo: 15, Description: "MALWAREBYTES LICENSE FOR 1-PC/1-YR", Qty: 1, Tax: "T1", PriceCents: 3999},
		},
		Tenders: []store.Tender{{Kind: "CARD", AmountCents: 12389, CardBrand: "VISA", CardLast4: "4242", AuthCode: "SIM123"}},
	}
	sale.Totals()
	return Doc{Company: "STRATFORD TECHNOLOGY", Location: loc, Customer: cust, Sale: sale, Operator: 1756,
		Manager: "TEST MANAGER", WorkOrder: wo, Ticket: tk, LaborRate: 6000}
}

func TestJobInvoiceIsPlainASCII(t *testing.T) {
	d := sample()
	pages := Text(d)
	checkPages(t, "invoice", pages)
	if len(pages) != 2 {
		t.Fatalf("want invoice + work log = 2 pages, got %d", len(pages))
	}
	all := strings.Join(pages[0].Lines, "\n")
	for _, want := range []string{"JOB INVOICE", "BRANCH MANAGER: TEST MANAGER", "OPERATOR: 1756",
		"12/30/2026 | 21:23 | B999 | B999-REG01 | 1756", "JOSE O'BRIEN", "$123.89", "*** SIMULATED - NOT A REAL PAYMENT ***"} {
		if !strings.Contains(all, want) {
			t.Errorf("invoice missing %q:\n%s", want, all)
		}
	}
	log := strings.Join(pages[1].Lines, "\n")
	for _, want := range []string{"WORK LOG", "1 HR 21 MIN (81 MINUTES, NOT ROUNDED)", "LINE OF THE WORK LOG"} {
		if !strings.Contains(log, want) {
			t.Errorf("work log missing %q:\n%s", want, log)
		}
	}
	var buf bytes.Buffer
	if err := Write(&buf, d); err != nil || buf.Len() < 1000 {
		t.Fatalf("pdf: %v (%d bytes)", err, buf.Len())
	}
}

func TestFormsFitOnePageAndBarcode(t *testing.T) {
	d := sample()
	fd := FormData{Company: d.Company, Location: d.Location, Manager: d.Manager, Customer: *d.Customer,
		WorkOrder: d.WorkOrder, Operator: 1756, Env: "DEVT", DiagFeeCents: 2999, UnclaimedDays: 90,
		Warranty: "30 days parts and labor", When: d.Sale.CreatedAt}
	for _, code := range FormCodes {
		if code == "QA" {
			fd.Customer = store.Customer{Account: "B-01-000000001-00-0000", Kind: "B", Business: "TEST BUSINESS LLC"}
		}
		pg, err := FormText(code, fd)
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		checkPages(t, code, []Page{pg})
		text := strings.Join(pg.Lines, "\n")
		for _, want := range []string{FormNames[code], "SAMPLE FORM - FOR TESTING ONLY", "FORM " + code + "-TEST-1", "OPERATOR 1756"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q:\n%s", code, want, text)
			}
		}
		if pg.Barcode == "" || !strings.HasPrefix(pg.Barcode, code+"-") {
			t.Errorf("%s barcode %q", code, pg.Barcode)
		}
		var buf bytes.Buffer
		if err := WritePDF(&buf, []Page{pg}); err != nil {
			t.Errorf("%s pdf: %v", code, err)
		}
		if dir := os.Getenv("SCIS_SHOTS"); dir != "" {
			os.WriteFile(filepath.Join(dir, "form-"+code+".pdf"), buf.Bytes(), 0o644)
		}
	}
}

func TestASCIIFold(t *testing.T) {
	if got := ASCII("José O’Brien – Café\t“ok”\x07"); got != `Jose O'Brien - Cafe "ok"` {
		t.Errorf("fold: %q", got)
	}
}

func TestGenericAccountNotOnPaper(t *testing.T) {
	d := sample()
	d.Customer = &store.Customer{Account: store.GenericConsumer, Kind: "C", FirstName: "STRATFORD", LastName: "CUSTOMER"}
	d.Sale.OverrideBy = "MGR"
	text := strings.Join(Text(d)[0].Lines, "\n")
	if !strings.Contains(text, "STRATFORD CUSTOMER") {
		t.Error("receipt should name STRATFORD CUSTOMER")
	}
	for _, bad := range []string{"\n42 ", "GENERIC", "OVERRIDE", "MGR"} {
		if strings.Contains(text, bad) {
			t.Errorf("receipt gives away the generic account (%q):\n%s", bad, text)
		}
	}
}

func TestTitleBandStandsOut(t *testing.T) {
	pages := Text(sample())
	found := false
	for i, l := range pages[0].Lines {
		if strings.TrimSpace(l) == "JOB INVOICE" {
			found = true
			if !pages[0].Big[i] || pages[0].Lines[i+1] != "" || !pages[0].Bold[i-1] || !pages[0].Bold[i+2] {
				t.Errorf("title line %d is not a double-size band: %q", i+1, l)
			}
		}
	}
	if !found {
		t.Error("job invoice has no title band")
	}
}
