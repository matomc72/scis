// Command scis runs the Stratford Company Information System: the SSH
// terminal server, a local console for development, and admin commands.
//
// Configuration comes from the environment (see README):
//
//	SCIS_DSN      postgres://scis:...@localhost/scis_devt
//	SCIS_ENV      PROD, TEST, DEVT (default) or EXPR
//	SCIS_LISTEN   address for the SSH server (default :2222)
//	SCIS_HOSTKEY  host key file (default ./scis_host_ed25519, made if missing)
//	SCIS_SPOOL    folder for receipt PDFs (default ./spool)
//	SCIS_COMPANY  company line (default STRATFORD TECHNOLOGY)
package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // time zones work even on a server without tzdata

	"github.com/gliderlabs/ssh"
	"github.com/matomc72/scis/internal/app"
	"github.com/matomc72/scis/internal/glpi"
	"github.com/matomc72/scis/internal/server"
	"github.com/matomc72/scis/internal/store"
	gossh "golang.org/x/crypto/ssh"
	xterm "golang.org/x/term"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func usage() {
	fmt.Fprint(os.Stderr, `usage: scis <command> [flags]

  serve                         run the SSH terminal server
  local -terminal ID            run one terminal on this console (development)
  migrate                       create or update the database tables
  user add USERNAME -first MICHAEL [-middle A] -last TOMC -job 30-02-01 -location B999
           [-operator 1756] [-domains BRANCH,LOCAL] [-subsystems TRAINING] [-endorse PO,SO]
                                (asks for the password; no -operator = next free number)
  user passwd USERNAME          set a new password (also unlocks)
  user unlock USERNAME          clear an L03LO lockout
  terminal add ID -location B999 [-domain BRANCH] -key "ssh-ed25519 AAAA..."
                                register a device's SSH public key as a terminal
  location manager CODE "FIRST LAST"
                                name printed as the location's manager on receipts
                                (blank = the General Manager whose home is CODE)
`)
	os.Exit(2)
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	if len(os.Args) < 2 {
		usage()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(ctx)
	case "local":
		err = local(ctx, os.Args[2:])
	case "migrate":
		err = migrate(ctx)
	case "user":
		err = userCmd(ctx, os.Args[2:])
	case "terminal":
		err = terminalCmd(ctx, os.Args[2:])
	case "location":
		err = locationCmd(ctx, os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "scis:", err)
		os.Exit(1)
	}
}

func openStore(ctx context.Context) (*store.Store, error) {
	dsn := os.Getenv("SCIS_DSN")
	if dsn == "" {
		return nil, errors.New("SCIS_DSN is not set")
	}
	return store.Open(ctx, dsn)
}

func config(st *store.Store) app.Config {
	e := strings.ToUpper(env("SCIS_ENV", "DEVT"))
	return app.Config{
		Company:  strings.ToUpper(env("SCIS_COMPANY", "STRATFORD TECHNOLOGY")),
		Env:      e,
		Store:    st,
		GLPI:     glpi.NewStub(),
		SpoolDir: env("SCIS_SPOOL", "spool"),
		Idle:     10 * time.Minute,
	}
}

func migrate(ctx context.Context) error {
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	applied, err := st.Migrate(ctx)
	for _, a := range applied {
		fmt.Println("applied", a)
	}
	if err == nil && len(applied) == 0 {
		fmt.Println("database is up to date")
	}
	return err
}

// ------------------------------------------------------------------ serve

func hostKey(path string) (gossh.Signer, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		_, priv, gerr := ed25519.GenerateKey(rand.Reader)
		if gerr != nil {
			return nil, gerr
		}
		blk, merr := gossh.MarshalPrivateKey(priv, "scis host key")
		if merr != nil {
			return nil, merr
		}
		b = pem.EncodeToMemory(blk)
		if werr := os.WriteFile(path, b, 0o600); werr != nil {
			return nil, werr
		}
		log.Printf("created host key %s", path)
	} else if err != nil {
		return nil, err
	}
	return gossh.ParsePrivateKey(b)
}

func serve(ctx context.Context) error {
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	cfg := config(st)
	if cfg.Env == "PROD" {
		log.Printf("WARNING: PROD with the GLPI stub and simulated reader; card charges will be refused")
	}
	signer, err := hostKey(env("SCIS_HOSTKEY", "scis_host_ed25519"))
	if err != nil {
		return fmt.Errorf("host key: %w", err)
	}
	srv := server.New(env("SCIS_LISTEN", ":2222"), st, cfg, signer)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Printf("SCIS %s (%s) listening on %s", app.Version, cfg.Env, srv.Addr)
	err = srv.ListenAndServe()
	if errors.Is(err, ssh.ErrServerClosed) {
		return nil
	}
	return err
}

// ------------------------------------------------------------------ local

func local(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("local", flag.ExitOnError)
	id := fs.String("terminal", "", "terminal ID to run as (must be registered)")
	fs.Parse(args)
	if *id == "" {
		return errors.New("-terminal is required")
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	t, err := st.Terminal(ctx, strings.ToUpper(*id))
	if err != nil {
		return fmt.Errorf("terminal %s: %w", *id, err)
	}
	if !xterm.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("local needs a real terminal")
	}
	old, err := xterm.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return err
	}
	defer xterm.Restore(int(os.Stdin.Fd()), old)
	cfg := config(st)
	cfg.Log = log.New(os.Stderr, "", log.LstdFlags)
	return app.Run(ctx, cfg, t, os.Stdin, os.Stdout)
}

// ------------------------------------------------------------------ admin

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.ToUpper(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	if xterm.IsTerminal(int(os.Stdin.Fd())) {
		b, err := xterm.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimRight(line, "\r\n"), err
}

func newPassword() (string, error) {
	p1, err := readPassword("New password (12+ characters): ")
	if err != nil {
		return "", err
	}
	if xterm.IsTerminal(int(os.Stdin.Fd())) {
		p2, err := readPassword("Again: ")
		if err != nil {
			return "", err
		}
		if p1 != p2 {
			return "", errors.New("passwords do not match")
		}
	}
	return p1, nil
}

func userCmd(ctx context.Context, args []string) error {
	if len(args) < 2 {
		usage()
	}
	verb, name := args[0], strings.ToUpper(args[1])
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	switch verb {
	case "add":
		fs := flag.NewFlagSet("user add", flag.ExitOnError)
		first := fs.String("first", "", "first name")
		middle := fs.String("middle", "", "middle name or initial (optional)")
		last := fs.String("last", "", "last name")
		opno := fs.Int("operator", 0, "operator number 1-9999 (0 = next free)")
		job := fs.String("job", "", "job code, e.g. 30-02-01")
		loc := fs.String("location", "", "home location, e.g. B999")
		doms := fs.String("domains", "BRANCH", "logon domains allowed")
		subs := fs.String("subsystems", "", "LOCAL sub-systems allowed")
		end := fs.String("endorse", "", "profile endorsements, e.g. PO,SO (SO = supervisor override)")
		fs.Parse(args[2:])
		if *first == "" || *last == "" || *job == "" || *loc == "" {
			return errors.New("-first, -last, -job and -location are required")
		}
		pw, err := newPassword()
		if err != nil {
			return err
		}
		u := store.User{Username: name, First: *first, Middle: *middle, Last: *last, OperatorNo: *opno, JobCode: *job, HomeLocation: strings.ToUpper(*loc),
			Domains: split(*doms), Subsystems: split(*subs), Endorsements: split(*end)}
		if u.Subsystems == nil {
			u.Subsystems = []string{}
		}
		if u.Endorsements == nil {
			u.Endorsements = []string{}
		}
		if err := st.AddUser(ctx, u, pw); err != nil {
			return err
		}
		st.Audit(ctx, "", "", "USER-ADD", name)
		added, err := st.User(ctx, name)
		if err != nil {
			return err
		}
		fmt.Printf("user added: %s\n", added.OperatorLine())
	case "passwd":
		pw, err := newPassword()
		if err != nil {
			return err
		}
		if err := st.SetPassword(ctx, name, pw); err != nil {
			return err
		}
		st.Audit(ctx, "", "", "USER-PASSWD", name)
		fmt.Println("password set for", name)
	case "unlock":
		if err := st.Unlock(ctx, name); err != nil {
			return err
		}
		st.Audit(ctx, "", "", "USER-UNLOCK", name)
		fmt.Println(name, "unlocked")
	default:
		usage()
	}
	return nil
}

func terminalCmd(ctx context.Context, args []string) error {
	if len(args) < 2 || args[0] != "add" {
		usage()
	}
	id := strings.ToUpper(args[1])
	fs := flag.NewFlagSet("terminal add", flag.ExitOnError)
	loc := fs.String("location", "", "location code, e.g. B999")
	dom := fs.String("domain", "BRANCH", "default logon domain")
	key := fs.String("key", "", "the device's SSH public key line")
	printer := fs.String("printer", "", "printer name (later)")
	fs.Parse(args[2:])
	if *loc == "" {
		return errors.New("-location is required")
	}
	t := store.Terminal{ID: id, Location: strings.ToUpper(*loc), Domain: strings.ToUpper(*dom), Printer: *printer, Pinpad: "SIMULATED"}
	if *key != "" {
		pk, _, _, _, err := gossh.ParseAuthorizedKey([]byte(*key))
		if err != nil {
			return fmt.Errorf("bad -key: %w", err)
		}
		t.Fingerprint = gossh.FingerprintSHA256(pk)
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.AddTerminal(ctx, t); err != nil {
		return err
	}
	st.Audit(ctx, "", "", "TERM-ADD", id+" "+t.Fingerprint)
	fmt.Printf("terminal %s at %s registered %s\n", id, t.Location, t.Fingerprint)
	return nil
}

func locationCmd(ctx context.Context, args []string) error {
	if len(args) < 2 || args[0] != "manager" {
		usage()
	}
	name := ""
	if len(args) > 2 {
		name = args[2]
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.SetLocationManager(ctx, args[1], name); err != nil {
		return err
	}
	st.Audit(ctx, "", "", "LOC-MGR", strings.ToUpper(args[1]+" "+name))
	fmt.Println("manager set for", strings.ToUpper(args[1]))
	return nil
}
