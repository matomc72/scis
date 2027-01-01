package receipt

import (
	"fmt"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/store"
)

// ClaimDoc is a printed EAP or PDAP claim summary for the HR file and the
// employee's copy.
type ClaimDoc struct {
	Company  string
	Location store.Location
	Manager  string
	Claim    store.EAPClaim
	Plan     store.EAPPlan
	Operator int
	Env      string
	When     time.Time // printed at, in the location's zone
}

func gpaText(h int) string { return fmt.Sprintf("%d.%02d", h/100, h%100) }

const classFmt = "%-2s %-26s %-11s %3s %10s %5s %4s %12s"

// ClaimSummary: who and what, every class with its math, the totals, the
// tax split once approved, and sign-off lines. HR staff show as operator
// numbers; the employee is named because they are the one being paid.
func ClaimSummary(d ClaimDoc) []Page {
	c := d.Claim
	title := "EAP CLAIM SUMMARY"
	if c.Program == "PDAP" {
		title = "PDAP CLAIM SUMMARY"
	}
	e := c.Employee
	name := strings.ToUpper(strings.TrimSpace(e.First + " " + e.Last))
	if name == "" {
		name = strings.ToUpper(e.FullName)
	}
	lines := letterhead(d.Company, d.Location, d.Manager, title)
	lines = append(lines,
		lr("CLAIM "+c.No, "PRINTED "+d.When.Format("01/02/2006 15:04")),
		lr(fmt.Sprintf("STATUS: %s", c.Status), fmt.Sprintf("OPERATOR: %04d", d.Operator)),
		fmt.Sprintf("EMPLOYEE: %s   EMPLOYEE NUMBER: %04d", name, e.OperatorNo),
	)
	if c.Program == "EAP" {
		a := c.Account
		lines = append(lines,
			fmt.Sprintf("STUDENT: %s (%s)   EAP ACCOUNT: %s", strings.ToUpper(a.StudentName), c.Relation, a.No),
			"SCHOOL: "+strings.ToUpper(a.SchoolName),
		)
		if a.SchoolAddress != "" {
			lines = append(lines, "        "+strings.ToUpper(a.SchoolAddress))
		}
		lines = append(lines,
			fmt.Sprintf("SEMESTER: %s %s   SCHOOL STATUS: %s", c.Semester, c.SchoolYear, c.Enrollment),
			rule('-'),
			fmt.Sprintf(classFmt, "#", "CLASS", "SUBJECT/NO", "CR", "PRICE/HR", "GRADE", "PCT", "REFUND"),
			rule('-'),
		)
		pct := d.Plan.FTGradePct
		if c.Enrollment == "PART-TIME" {
			pct = d.Plan.PTGradePct
		}
		credits := 0
		for i, cl := range c.Classes {
			p := 0
			if gi := strings.Index("ABCDF", cl.Grade); gi >= 0 && gi < len(pct) {
				p = pct[gi]
			}
			credits += cl.Credits
			lines = append(lines, fmt.Sprintf(classFmt, fmt.Sprint(i+1), trim(cl.Name, 26), trim(cl.Subject, 11),
				fmt.Sprint(cl.Credits), money(cl.PriceCents), cl.Grade, fmt.Sprintf("%d%%", p), money(cl.AwardCents)))
		}
		lines = append(lines,
			rule('-'),
			total(fmt.Sprintf("TUITION (%d CREDITS x PRICE PER CREDIT HOUR)", credits), money(c.TuitionCents)),
			total("TUITION REFUNDED BY GRADE", money(c.TuitionAward)),
			total(fmt.Sprintf("GPA %s BONUS FOR THE SEMESTER", gpaText(c.GPA)), money(c.GPABonus)),
			total(fmt.Sprintf("BOOKS %s x %d%%", money(c.BooksCents), booksPct(d.Plan, c.Enrollment)), money(c.BooksAward)),
		)
	} else {
		passed := "N/A"
		if !c.PassedOn.IsZero() {
			passed = c.PassedOn.Format("01/02/2006")
		}
		lines = append(lines,
			fmt.Sprintf("CERTIFICATION: %s %s", c.CertIssuer, c.CertName),
			fmt.Sprintf("ACTIVITY: CERTIFICATION %s   PASSED: %s", c.CertActivity, passed),
			"LICENSE/CERTIFICATION NUMBER: "+or(c.LicenseNo, "NONE"),
			rule('-'),
			total("EXAM OR RENEWAL FEE (BOOKS AND STUDY MATERIALS NOT PAID)", money(c.FeeCents)),
		)
	}
	lines = append(lines, total("TOTAL REIMBURSEMENT", money(c.TotalCents)))
	switch c.Status {
	case "APPROVED", "EXPORTED":
		lines = append(lines,
			total(fmt.Sprintf("TAX-FREE PART (%d)", c.TaxYear), money(c.TotalCents-c.TaxableCents)),
			total("TAXABLE PART (PAID THROUGH PAYROLL)", money(c.TaxableCents)),
			"",
			fmt.Sprintf("APPROVED %s BY OPERATOR %04d", c.DecidedAt.In(d.When.Location()).Format("01/02/2006"),
				c.DecidedOperator),
		)
		if c.ExportBatch != "" {
			lines = append(lines, "SENT TO PAYROLL IN BATCH "+c.ExportBatch)
		}
	case "DENIED":
		lines = append(lines, "", fmt.Sprintf("DENIED %s BY OPERATOR %04d: %s",
			c.DecidedAt.In(d.When.Location()).Format("01/02/2006"), c.DecidedOperator, strings.ToUpper(c.DenyReason)))
	default:
		lines = append(lines, "", "WAITING FOR APPROVAL. THE TAX SPLIT IS WORKED OUT WHEN IT IS APPROVED.")
	}
	lines = append(lines, "", fmt.Sprintf("ENTERED %s BY OPERATOR %04d",
		c.EnteredAt.In(d.When.Location()).Format("01/02/2006"), c.EnteredOperator), "")
	if c.Program == "EAP" {
		lines = append(lines, wrap("ON FILE: THE SCHOOL'S TRANSCRIPT FOR THIS SEMESTER AND THE BOOK RECEIPTS. "+
			"ONE TRANSCRIPT PER SEMESTER, FROM THE SCHOOL ON THE EAP ACCOUNT. LAB, SUPPORT AND OTHER FEES "+
			"ARE NOT REIMBURSED.", PageCols)...)
	} else {
		lines = append(lines, wrap("ON FILE: A COPY OF THE CERTIFICATION (WITH ITS LICENSE NUMBER) AND THE "+
			"RECEIPT OR INVOICE FOR THE EXAM OR RENEWAL.", PageCols)...)
	}
	lines = append(lines, "",
		"HR REVIEWED BY: ______________________________   DATE: ____________",
		"",
		"NOTE: STRATFORD RESERVES THE RIGHT TO EDIT, STOP OR END THIS PROGRAM AT ANY TIME.")
	return paginate(lines, func(p, of int) string {
		return fmt.Sprintf("%s | %s | PAGE %d OF %d", c.No, d.Env, p, of)
	})
}

func booksPct(p store.EAPPlan, enrollment string) int {
	if enrollment == "PART-TIME" {
		return p.PTBooksPct
	}
	return p.FTBooksPct
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
