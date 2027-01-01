package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/matomc72/scis/internal/store"
)

const (
	f10 = "\x1b[21~"
	f11 = "\x1b[23~"
)

// accept presses Enter on CHANGE WHICH LINE once it is on screen.
func (tm *term) accept() {
	tm.t.Helper()
	tm.expect("CHANGE WHICH LINE?")
	time.Sleep(50 * time.Millisecond)
	tm.send(cr)
}

// TestEAP: HR opens an EAP account for an employee, enters a semester
// turn-in form with three classes and a PDAP exam fee, a manager with the
// EA endorsement approves one by 2-key turn and denies the other, and the
// approved claim goes out in the payroll export.
func TestEAP(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tm, spool := startSession(t, st, "DEVT")
	for _, u := range []store.User{
		{Username: "HRA", First: "TEST", Last: "HRASSOC", OperatorNo: 2001, JobCode: "10-07-01", HomeLocation: "CO"},
		{Username: "HRM", First: "TEST", Last: "HRMGR", OperatorNo: 2002, JobCode: "10-07-02", HomeLocation: "CO",
			Endorsements: []string{"EA"}},
	} {
		u.Domains, u.Subsystems = []string{"BRANCH"}, []string{}
		if u.Endorsements == nil {
			u.Endorsements = []string{}
		}
		if err := st.AddUser(ctx, u, pw); err != nil {
			t.Fatal(err)
		}
	}

	tm.expect("LOGON USERNAME")
	tm.send("hra"+cr, pw+cr, cr)
	tm.expect("MAIN MENU")
	tm.expect("1  HUMAN RESOURCES DEPARTMENT")
	tm.send("1" + cr)
	tm.expect("HUMAN RESOURCES MENU")
	tm.shot("30-hr-menu")

	// ---- open an EAP account for CLERK
	tm.send("1" + cr)
	tm.expect("EMPLOYEE LOGON ID")
	tm.send("nobody" + cr)
	tm.accept()
	tm.expect("E01E")
	tm.send("1"+cr, "clerk"+cr)
	tm.accept()
	tm.expect("OPEN EAP ACCOUNT")
	tm.send(cr, cr, "lakeland community college"+cr, "7700 clocktower dr, kirtland, oh 44094"+cr)
	tm.expect("CHANGE WHICH LINE?")
	tm.shot("31-open-eap-account")
	tm.accept()
	tm.expect("OPENED FOR CLERK")
	acct, err := st.ActiveEAPAccount(ctx, "CLERK")
	if err != nil || acct.Relation != "SELF" || acct.StudentName != "TEST CLERK" {
		t.Fatalf("account %+v %v", acct, err)
	}
	// only one active account
	tm.send("1"+cr, "clerk"+cr)
	tm.accept()
	tm.expect("E02E")

	// ---- EAP turn-in form: fall semester, full-time, three classes
	tm.send("3"+cr, "clerk"+cr)
	tm.accept()
	tm.expect("EAP TURN-IN FORM")
	tm.send("F", cr, cr, "F", cr, "N", cr, "Y", cr, "319.99"+cr)
	tm.expect("CHANGE WHICH LINE?")
	tm.send(cr)
	tm.expect("E05E") // not in good standing
	tm.send("8"+cr, "Y", cr)
	tm.accept()
	tm.expect("EAP CLASSES FALL")
	for _, cl := range [][]string{
		{"eff public speaking", "comm 1000", "3", "100.00", "A"},
		{"college algebra", "math 1100", "4", "100.00", "B"},
		{"intro to networking", "itnt 1010", "3", "100.00", "C"},
	} {
		tm.send(cr)
		tm.expect("ADD CLASS")
		tm.send(cl[0]+cr, cl[1]+cr, cl[2]+cr, cl[3]+cr, cl[4], cr)
		tm.accept()
		tm.expect("EAP CLASSES FALL")
	}
	// 300 + 300 + 150 tuition, GPA 3.00 -> 750, books 160.00
	tm.expect("GPA 3.00")
	tm.expect("1,660.00")
	tm.shot("32-eap-classes")
	tm.send(f12)
	tm.expect("SUBMIT EAP CLAIM FOR 1,660.00?")
	tm.send("Y" + cr)
	tm.expect("SUBMITTED FOR APPROVAL")
	claims, _ := st.EAPClaims(ctx, "SUBMITTED", "CLERK")
	if len(claims) != 1 || claims[0].TotalCents != 166000 || claims[0].GPA != 300 {
		t.Fatalf("claims %+v", claims)
	}
	eapNo := claims[0].No
	if _, err := os.Stat(filepath.Join(spool, eapNo+".pdf")); err != nil {
		t.Fatalf("claim summary not spooled: %v", err)
	}
	// one transcript per semester
	dup := claims[0]
	dup.Classes = []store.EAPClass{{Name: "X", Credits: 1, PriceCents: 100, Grade: "A"}}
	if err := st.SubmitEAPClaim(ctx, &dup); !errors.Is(err, store.ErrEAPSemester) {
		t.Fatalf("second fall transcript: %v", err)
	}

	// ---- PDAP: CompTIA Security+ exam fee
	tm.send("4"+cr, "clerk"+cr)
	tm.accept()
	tm.expect("PDAP TURN-IN FORM")
	tm.send(cr, "S", cr, cr, "comp001234567"+cr, "12/15/26"+cr, "425.00"+cr, "Y", cr, "Y", cr)
	tm.expect("CHANGE WHICH LINE?")
	tm.expect("SECURITY+")
	tm.shot("33-pdap-form")
	tm.accept()
	tm.expect("SUBMIT PDAP CLAIM FOR 425.00?")
	tm.send("Y" + cr)
	tm.expect("SUBMITTED FOR APPROVAL")

	// ---- approve the EAP claim: HRA entered it and has no EA, so it takes
	// a 2-key turn; the employee can't approve their own claim
	tm.send("6" + cr)
	tm.expect("CLAIMS WAITING FOR APPROVAL")
	tm.shot("34-claims-waiting")
	tm.send("2" + cr) // newest first: PDAP is line 1
	tm.expect("EAP CLAIM " + eapNo)
	tm.expect("F10=APPROVE")
	tm.shot("35-eap-claim")
	tm.send(f10)
	tm.expect("APPROVER USERNAME")
	tm.send("clerk"+cr, pw+cr)
	tm.expect("APPROVAL REFUSED") // no EA endorsement
	tm.send(f10)
	tm.expect("APPROVER USERNAME")
	tm.send("hrm"+cr, pw+cr)
	tm.expect("750.00 TAXABLE") // GPA bonus; tuition + books are under the yearly cap
	c, _ := st.EAPClaim(ctx, eapNo)
	if c.Status != "APPROVED" || c.DecidedBy != "HRM" || c.TaxableCents != 75000 || c.TaxYear == 0 {
		t.Fatalf("approved claim %+v", c)
	}
	tm.send(f6)
	tm.expect("PRINTED TO")
	tm.send(f3)

	// ---- deny the PDAP claim
	tm.expect("CLAIMS WAITING FOR APPROVAL")
	tm.send("1" + cr)
	tm.expect("PDAP CLAIM")
	tm.send(f11)
	tm.expect("WHY DENIED?")
	tm.send("receipt is for a practice test"+cr, "hrm"+cr, pw+cr)
	tm.expect("DENIED")
	if left, _ := st.EAPClaims(ctx, "SUBMITTED", ""); len(left) != 0 {
		t.Fatalf("still waiting: %+v", left)
	}

	// the employee, or whoever entered it, can never approve, even with EA
	pd := store.EAPClaim{Program: "PDAP", Username: "CLERK", Relation: "SELF", CertIssuer: "COMPTIA",
		CertName: "A+", CertActivity: "RENEWAL", FeeCents: 5000, TotalCents: 5000, EnteredBy: "HRM"}
	if err := st.SubmitEAPClaim(ctx, &pd); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"CLERK", "HRM"} {
		if _, err := st.ApproveEAPClaim(ctx, pd.No, who, 1, 2027); !errors.Is(err, store.ErrSelfApproval) {
			t.Fatalf("%s approving: %v", who, err)
		}
	}
	if err := st.DenyEAPClaim(ctx, pd.No, "HRA", 2001, "TEST"); err != nil {
		t.Fatal(err)
	}

	// ---- payroll export: only the approved claim, once
	rows, err := st.ExportEAP(ctx, "EAPX-TEST")
	if err != nil || len(rows) != 1 || rows[0].ClaimNo != eapNo || rows[0].Total != 166000 || rows[0].Taxable != 75000 {
		t.Fatalf("export %+v %v", rows, err)
	}
	if again, _ := st.ExportEAP(ctx, "EAPX-TEST2"); len(again) != 0 {
		t.Fatalf("exported twice: %+v", again)
	}
	if dir := os.Getenv("SCIS_SHOTS"); dir != "" {
		b, _ := os.ReadFile(filepath.Join(spool, eapNo+".pdf"))
		os.WriteFile(filepath.Join(dir, "EAP-CLAIM-SAMPLE.pdf"), b, 0o644)
	}
}
