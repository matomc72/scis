package server

// End-to-end test over real SSH: logon, menus, customer, work order through
// pickup with a job invoice, and a merchandise transaction with a price
// override. Needs a throwaway PostgreSQL database:
//
//	SCIS_TEST_DSN=postgres://scis:scisdev@localhost/scis_test go test ./...
//
// The test DROPS AND RECREATES the public schema of that database.
// Set SCIS_SHOTS=/some/dir to save HTML screenshots of key screens.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matomc72/scis/internal/app"
	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/vt"
	gossh "golang.org/x/crypto/ssh"
)

const (
	f3  = "\x1bOR"
	f6  = "\x1b[17~"
	f7  = "\x1b[18~"
	f8  = "\x1b[19~"
	f12 = "\x1b[24~"
	cr  = "\r"
	pw  = "correct horse battery"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("SCIS_TEST_DSN")
	if dsn == "" {
		t.Skip("SCIS_TEST_DSN not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

type term struct {
	t     *testing.T
	in    io.WriteCloser
	scr   *vt.Screen
	shots string
}

func (tm *term) send(keys ...string) {
	for _, k := range keys {
		if _, err := io.WriteString(tm.in, k); err != nil {
			tm.t.Fatal(err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// expect waits until the screen shows text.
func (tm *term) expect(text string) {
	tm.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(tm.scr.Dump(), text) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	tm.t.Fatalf("screen never showed %q:\n%s", text, tm.scr.Dump())
}

func (tm *term) shot(name string) {
	if tm.shots == "" {
		return
	}
	time.Sleep(100 * time.Millisecond)
	os.WriteFile(filepath.Join(tm.shots, name+".html"), []byte(tm.scr.HTML(name)), 0o644)
	os.WriteFile(filepath.Join(tm.shots, name+".txt"), []byte(tm.scr.Dump()), 0o644)
}

// startSession seeds two users and a terminal, starts the SSH server in env
// and connects as the terminal.
func startSession(t *testing.T, st *store.Store, env string) (*term, string) {
	t.Helper()
	ctx := context.Background()
	if err := st.AddUser(ctx, store.User{Username: "CLERK", First: "TEST", Middle: "Q", Last: "CLERK", OperatorNo: 1756, JobCode: "30-02-01", HomeLocation: "B999",
		Domains: []string{"BRANCH", "LOCAL"}, Subsystems: []string{"TRAINING"}, Endorsements: []string{}}, pw); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUser(ctx, store.User{Username: "MGR", First: "TEST", Last: "MANAGER", JobCode: "30-01-01", HomeLocation: "B999",
		Domains: []string{"BRANCH"}, Subsystems: []string{}, Endorsements: []string{"PO", "SO"}}, pw); err != nil {
		t.Fatal(err)
	}
	_, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	clientSigner, _ := gossh.NewSignerFromKey(clientPriv)
	if err := st.AddTerminal(ctx, store.Terminal{ID: "B999-REG01", Location: "B999", Domain: "BRANCH",
		Fingerprint: gossh.FingerprintSHA256(clientSigner.PublicKey()), Pinpad: "SIMULATED"}); err != nil {
		t.Fatal(err)
	}
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, _ := gossh.NewSignerFromKey(hostPriv)
	spool := t.TempDir()
	cfg := app.Config{Company: "STRATFORD TECHNOLOGY", Env: env, Store: st, GLPI: glpi.NewStub(), SpoolDir: spool,
		Log: log.New(io.Discard, "", 0)}
	srv := New("127.0.0.1:0", st, cfg, hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	// an unregistered key is refused
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	otherSigner, _ := gossh.NewSignerFromKey(otherPriv)
	if _, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{User: "x",
		Auth: []gossh.AuthMethod{gossh.PublicKeys(otherSigner)}, HostKeyCallback: gossh.InsecureIgnoreHostKey()}); err == nil {
		t.Fatal("unregistered key was let in")
	}

	client, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{User: "terminal",
		Auth: []gossh.AuthMethod{gossh.PublicKeys(clientSigner)}, HostKeyCallback: gossh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	sess, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatal(err)
	}
	scr := vt.New()
	sess.Stdout = scr
	in, _ := sess.StdinPipe()
	if err := sess.Shell(); err != nil {
		t.Fatal(err)
	}
	return &term{t: t, in: in, scr: scr, shots: os.Getenv("SCIS_SHOTS")}, spool
}

func TestProdIsNavyAndRefusesTheSimulator(t *testing.T) {
	st := testStore(t)
	tm, _ := startSession(t, st, "PROD")
	tm.expect("LOGON USERNAME")
	if strings.Contains(tm.scr.Dump(), "NOT FOR LIVE BUSINESS") {
		t.Fatal("PROD logon must not carry the test banner")
	}
	tm.send("mgr"+cr, pw+cr, cr)
	tm.expect("MAIN MENU")
	if c := tm.scr.Cell(10, 40); c.BG != 17 {
		t.Fatalf("PROD background should be navy 17, got %d", c.BG)
	}
	tm.expect("Test Manager - mgr - 1001") // next free operator number
	// line 1 shows the branch's own clock (Eastern), not the server's
	ny, _ := time.LoadLocation("America/New_York")
	line1 := tm.scr.Text(1)
	before, after := time.Now().Add(-time.Minute).In(ny), time.Now().Add(time.Minute).In(ny)
	if !strings.Contains(line1, before.Format("01/02/06  15:")) && !strings.Contains(line1, after.Format("01/02/06  15:")) {
		t.Fatalf("line 1 should show Eastern time, got %q", line1)
	}
	// General Manager sees 5 departments numbered 1-5 with no gaps
	tm.expect("3  WAREHOUSE FUNCTIONS")
	tm.expect("5  ACCOUNTING DEPARTMENT")
	tm.shot("00-prod-main-menu")
	tm.send("1"+cr, "1"+cr, "42"+cr) // mgr holds SO, so no second person
	tm.expect("SUPERVISOR OVERRIDE BY MGR")
	tm.send("760243"+cr, f12, "2", cr, cr)
	tm.expect("P01E")
}

func TestEndToEnd(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tm, spool := startSession(t, st, "DEVT")
	scr := tm.scr

	// ---- logon
	tm.expect("LOGON USERNAME")
	tm.expect("B999-REG01")
	tm.send("clerk"+cr, "wrong password!"+cr, cr)
	tm.expect("L01E")
	tm.send("clerk"+cr, pw+cr)
	tm.expect("LOGON DOMAIN")
	tm.shot("01-logon-domain-dropdown")
	tm.send(cr)
	tm.expect("MAIN MENU")
	tm.expect("1  SALES DEPARTMENT")
	tm.expect("Test Q. Clerk - clerk - 1756") // line 2, under S . C . I . S .
	tm.expect("2  FRONT OFFICE")
	if strings.Contains(scr.Dump(), "ACCOUNTING") {
		t.Fatal("front office job code should not see ACCOUNTING")
	}
	if c := scr.Cell(10, 40); c.BG != 236 {
		t.Fatalf("DEVT background should be 236, got %d", c.BG)
	}
	tm.shot("02-main-menu")
	tm.send("6" + cr) // accounting: hidden for this job
	tm.expect("F03E")

	// ---- create customer
	tm.send("2"+cr, "6"+cr)
	tm.expect("CREATE CUSTOMER ACCOUNT")
	tm.send(cr) // ACCOUNT TYPE: C
	tm.send("john"+cr, "doe"+cr, "2500 stratford blvd"+cr, cr, cr, cr, "44077"+cr, "4405550100"+cr, "john@example.com"+cr)
	tm.expect("CHANGE WHICH LINE?")
	tm.shot("03-new-customer")
	tm.send(cr)
	tm.expect("CUSTOMER ACCOUNT")
	tm.expect("C-01-")
	tm.expect("440-555-0100")

	// ---- work order from the customer screen (F8)
	tm.send(f8)
	tm.expect("NEW WORK ORDER")
	tm.send("12344"+cr, "dell optiplex 3040"+cr, "abc123"+cr, "will not boot"+cr, cr, "150"+cr)
	tm.expect("CHANGE WHICH LINE?")
	tm.send(cr)
	tm.expect("CHECKED IN ON GLPI TICKET 12344")
	var woNo string
	if err := st.DB.QueryRow(ctx, `SELECT wo_no FROM work_orders`).Scan(&woNo); err != nil {
		t.Fatal(err)
	}
	// print the Service Authorization (plain ASCII, with barcode)
	tm.send(f6)
	tm.expect("PRINT FORM")
	tm.send(cr)
	tm.expect("SERVICE AUTHORIZATION PRINTED")
	if fi, err := os.Stat(filepath.Join(spool, "SA-"+woNo+".pdf")); err != nil || fi.Size() < 500 {
		t.Fatalf("SA form not spooled: %v", err)
	}
	// CI -> DG needs the Service Authorization
	tm.send(f7)
	tm.expect("NEW STATUS")
	tm.shot("04-work-order-status")
	tm.send(cr, "y"+cr)
	tm.expect("STATUS NOW DG")
	tm.send(f8)
	tm.expect("1 HR 21 MIN") // stub ticket 12344: 60 + 21 minutes
	tm.expect("81.00")
	tm.shot("05-labor-from-glpi")
	tm.send(cr)
	tm.send(f7, "3", cr) // DG -> IR
	tm.expect("STATUS NOW IR")
	tm.send(f7, cr) // IR -> QC
	tm.expect("STATUS NOW QC")
	tm.send(f7, cr) // QC -> RP
	tm.expect("STATUS NOW RP")
	tm.send(f3) // leave work order
	tm.expect("CUSTOMER ACCOUNT")
	tm.send(f3)
	tm.expect("FRONT OFFICE MENU")

	// ---- pickup: job invoice with labor + a license, paid by simulated card
	tm.send("4"+cr, woNo+cr, "y"+cr)
	tm.expect("JOB INVOICE " + woNo)
	tm.expect("LABOR 1 HR 21 MIN")
	tm.send("15" + cr)
	tm.expect("MALWAREBYTES")
	tm.expect("123.89")
	tm.shot("06-job-invoice")
	tm.send(f12)
	tm.expect("TENDER TYPE")
	tm.send("2", cr, cr) // CARD, full amount
	tm.expect("SIMULATED READER")
	tm.shot("07-simulated-reader")
	tm.send(cr) // APPROVE
	tm.expect("COMPLETE")
	tm.expect("IS NOW PU")
	tm.shot("08-invoice-complete")
	tm.send(cr)
	tm.expect("FRONT OFFICE MENU")
	tm.send(f3)
	tm.expect("MAIN MENU")

	// ---- merchandise transaction with a price override (2-key turn)
	// no walk-ins: the customer comes first; 42 is the generic consumer
	// account and needs a supervisor override (SO) from someone else
	tm.send("1"+cr, "1"+cr)
	tm.expect("NEW ORDER - FIND CUSTOMER")
	if strings.Contains(tm.scr.Dump(), "42") {
		t.Fatal("the find-customer screen must not hint at the generic accounts")
	}
	tm.shot("09a-new-order-find-customer")
	tm.send("42" + cr)
	tm.expect("SUPERVISOR OVERRIDE NEEDED")
	tm.send("mgr"+cr, pw+cr)
	tm.expect("CREATE NEW ORDER")
	tm.expect("CUSTOMER: STRATFORD CUSTOMER  (SO mgr)")
	tm.send("760243"+cr, "755760"+cr, "755760"+cr)
	tm.expect("USB-C 6FT")
	tm.send("22" + cr) // a service item can't go on a transaction
	tm.expect("I03E")
	tm.send(f8, "1"+cr)
	tm.expect("CHANGE LINE ITEM 1")
	tm.send("3"+cr, "199.99"+cr, cr)
	tm.expect("APPROVER USERNAME")
	tm.send("mgr"+cr, pw+cr)
	tm.expect("257.35") // 199.99 + 2 x 19.98 = 239.95 + 7.25% tax 17.40
	tm.shot("09-transaction")
	tm.send(f12, cr, "300"+cr) // CASH 300.00
	tm.expect("COMPLETE")
	tm.expect("42.65")
	tm.shot("10-transaction-complete")
	tm.send(cr)
	tm.expect("SALES MENU")

	// ---- check the database
	var status string
	st.DB.QueryRow(ctx, `SELECT status FROM work_orders WHERE wo_no=$1`, woNo).Scan(&status)
	if status != "PU" {
		t.Errorf("work order status %s, want PU", status)
	}
	rows, _ := st.DB.Query(ctx, `SELECT doc_no, doc_kind, total_cents, simulated FROM sales ORDER BY created_at`)
	type doc struct {
		no, kind string
		total    int64
		sim      bool
	}
	var docs []doc
	for rows.Next() {
		var d doc
		rows.Scan(&d.no, &d.kind, &d.total, &d.sim)
		docs = append(docs, d)
	}
	rows.Close()
	if len(docs) != 2 {
		t.Fatalf("want 2 sales, got %v", docs)
	}
	if !strings.HasPrefix(docs[0].no, "I-") || docs[0].kind != "INVOICE" || docs[0].total != 12389 || !docs[0].sim {
		t.Errorf("invoice wrong: %+v", docs[0])
	}
	if !strings.HasPrefix(docs[1].no, "TC-") || docs[1].kind != "TRANSACTION" || docs[1].total != 25735 || docs[1].sim {
		t.Errorf("transaction wrong: %+v", docs[1])
	}
	var acct, by string
	st.DB.QueryRow(ctx, `SELECT account, override_by FROM sales WHERE doc_no=$1`, docs[1].no).Scan(&acct, &by)
	if acct != "42" || by != "MGR" {
		t.Errorf("generic sale account %q override %q, want 42 / mgr", acct, by)
	}
	if _, err := st.DB.Exec(ctx, `INSERT INTO sales (doc_no, doc_kind, location, terminal, username, subtotal_cents,
		tax_cents, total_cents, tax_rate_bp, simulated, env) VALUES ('TC-000000001','TRANSACTION','B999','X','clerk',0,0,0,0,false,'DEVT')`); err == nil {
		t.Error("database accepted a sale with no account")
	}
	var lc string
	st.DB.QueryRow(ctx, `SELECT lc FROM sale_lines WHERE doc_no=$1 AND line_no=1`, docs[1].no).Scan(&lc)
	if lc != "PO" {
		t.Errorf("price override line code %q, want PO", lc)
	}
	for _, d := range docs {
		fi, err := os.Stat(filepath.Join(spool, d.no+".pdf"))
		if err != nil || fi.Size() < 1000 {
			t.Errorf("receipt PDF for %s missing or tiny: %v", d.no, err)
		}
		if tm.shots != "" {
			b, _ := os.ReadFile(filepath.Join(spool, d.no+".pdf"))
			os.WriteFile(filepath.Join(tm.shots, d.kind+".pdf"), b, 0o644)
		}
	}
	var audits int
	st.DB.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE code='M05K2'`).Scan(&audits)
	if audits != 2 { // generic account 42 + the price override
		t.Errorf("want 2 M05K2 audit rows, got %d", audits)
	}

	// ---- log off, then a TRAINING logon turns the screen purple
	tm.send(f3)
	tm.expect("MAIN MENU")
	tm.send(f3, "y"+cr)
	tm.expect("LOGON USERNAME")
	tm.send("clerk"+cr, pw+cr, "5", cr, cr) // LOCAL, then SUB-SYSTEM TRAINING
	tm.expect("MAIN MENU")
	tm.expect("TRAINING")
	if c := scr.Cell(10, 40); c.BG != 54 {
		t.Fatalf("TRAINING background should be purple 54, got %d", c.BG)
	}
	tm.shot("11-training-main-menu")
}

func TestLockoutAfterFiveBadPasswords(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	st.AddUser(ctx, store.User{Username: "LOCKME", First: "LOCK", Last: "ME", JobCode: "30-02-01", HomeLocation: "B999",
		Domains: []string{"BRANCH"}, Subsystems: []string{}, Endorsements: []string{}}, pw)
	for i := 1; i <= 4; i++ {
		if _, err := st.CheckLogon(ctx, "lockme", "nope"); err != store.ErrBadLogon {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if _, err := st.CheckLogon(ctx, "lockme", "nope"); err != store.ErrLocked {
		t.Fatalf("5th bad password should lock (L03LO), got %v", err)
	}
	if _, err := st.CheckLogon(ctx, "lockme", pw); err != store.ErrLocked {
		t.Fatalf("locked account must refuse the right password too, got %v", err)
	}
	st.Unlock(ctx, "lockme")
	if _, err := st.CheckLogon(ctx, "lockme", pw); err != nil {
		t.Fatalf("after unlock: %v", err)
	}
}
