package main

import (
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/store"
)

func intList(v string, n int) ([]int, error) {
	parts := strings.Split(v, ",")
	if len(parts) != n {
		return nil, fmt.Errorf("%q needs %d numbers", v, n)
	}
	out := make([]int, n)
	for i, p := range parts {
		x, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || x < 0 {
			return nil, fmt.Errorf("%q: %q is not a whole number", v, p)
		}
		out[i] = x
	}
	return out, nil
}

func join[T int | int64](xs []T, div T) string {
	s := make([]string, len(xs))
	for i, x := range xs {
		s[i] = fmt.Sprint(x / div)
	}
	return strings.Join(s, ",")
}

func dollars(c int64) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }

func eapCmd(ctx context.Context, args []string) error {
	if len(args) < 1 {
		usage()
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	switch args[0] {
	case "plan":
		p, err := st.EAPPlan(ctx)
		if err != nil {
			return err
		}
		fs := flag.NewFlagSet("eap plan", flag.ExitOnError)
		ftg := fs.String("ft-grades", join(p.FTGradePct, 1), "full-time % of tuition back for A,B,C,D,F")
		ptg := fs.String("pt-grades", join(p.PTGradePct, 1), "part-time % of tuition back for A,B,C,D,F")
		ftb := fs.String("ft-gpa", join(p.FTGPABonus, 100), "full-time GPA bonus dollars for 4.0+,3.0-3.99,2.0-2.99,1.0-1.99")
		ptb := fs.String("pt-gpa", join(p.PTGPABonus, 100), "part-time GPA bonus dollars for the same bands")
		fs.IntVar(&p.FTBooksPct, "ft-books", p.FTBooksPct, "full-time % of book cost back")
		fs.IntVar(&p.PTBooksPct, "pt-books", p.PTBooksPct, "part-time % of book cost back")
		capD := fs.Int64("tax-free-cap", p.TaxFreeCap/100, "tax-free dollars per employee per calendar year (IRS section 127)")
		fs.Parse(args[1:])
		if fs.NFlag() > 0 {
			var e error
			if p.FTGradePct, e = intList(*ftg, 5); e != nil {
				return e
			}
			if p.PTGradePct, e = intList(*ptg, 5); e != nil {
				return e
			}
			for _, x := range append(append([]int{}, p.FTGradePct...), p.PTGradePct...) {
				if x > 100 {
					return errors.New("a grade percentage can't be over 100")
				}
			}
			for _, pair := range []struct {
				v   string
				dst *[]int64
			}{{*ftb, &p.FTGPABonus}, {*ptb, &p.PTGPABonus}} {
				xs, e := intList(pair.v, 4)
				if e != nil {
					return e
				}
				*pair.dst = make([]int64, 4)
				for i, x := range xs {
					(*pair.dst)[i] = int64(x) * 100
				}
			}
			if p.FTBooksPct > 100 || p.PTBooksPct > 100 || p.FTBooksPct < 0 || p.PTBooksPct < 0 || *capD < 0 {
				return errors.New("book percentages are 0-100 and the cap can't be negative")
			}
			p.TaxFreeCap = *capD * 100
			if err := st.SetEAPPlan(ctx, p); err != nil {
				return err
			}
			st.Audit(ctx, "", "", "EAP-PLAN", fmt.Sprintf("%+v", p))
		}
		fmt.Printf("tuition back by grade A/B/C/D/F  full-time %s %%   part-time %s %%\n", join(p.FTGradePct, 1), join(p.PTGradePct, 1))
		fmt.Printf("GPA bonus 4.0/3.0/2.0/1.0 ($)   full-time %s   part-time %s\n", join(p.FTGPABonus, 100), join(p.PTGPABonus, 100))
		fmt.Printf("books back                      full-time %d %%   part-time %d %%\n", p.FTBooksPct, p.PTBooksPct)
		fmt.Printf("tax-free per employee per year  $%s (employee's own tuition and books only)\n", dollars(p.TaxFreeCap))
		return nil
	case "export":
		fs := flag.NewFlagSet("eap export", flag.ExitOnError)
		out := fs.String("out", "", "CSV file to write (must not exist)")
		fs.Parse(args[1:])
		if *out == "" {
			return errors.New("-out FILE.csv is required")
		}
		// O_EXCL: never overwrite an earlier batch; 0600: it holds pay data
		fh, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		batch := "EAPX-" + time.Now().UTC().Format("20060102-150405")
		rows, err := st.ExportEAP(ctx, batch)
		if err != nil {
			fh.Close()
			os.Remove(*out)
			return err
		}
		w := csv.NewWriter(fh)
		w.Write([]string{"batch", "claim_no", "program", "logon_id", "employee_number", "employee_name", "tax_year",
			"approved_utc", "total", "tax_free", "taxable"})
		var sum int64
		for _, r := range rows {
			w.Write([]string{r.Batch, r.ClaimNo, r.Program, r.Username, fmt.Sprintf("%04d", r.OperatorNo), r.Name,
				fmt.Sprint(r.TaxYear), r.ApprovedAt.UTC().Format(time.RFC3339), dollars(r.Total),
				dollars(r.Total - r.Taxable), dollars(r.Taxable)})
			sum += r.Total
		}
		w.Flush()
		if err := w.Error(); err != nil {
			fh.Close()
			return fmt.Errorf("claims are marked EXPORTED in batch %s but the file failed: %w", batch, err)
		}
		if err := fh.Close(); err != nil {
			return err
		}
		st.Audit(ctx, "SYSTEM", "", "EAP-EXPORT", fmt.Sprintf("%s %d claims %s", batch, len(rows), dollars(sum)))
		fmt.Printf("batch %s: %d claims, $%s, written to %s\n", batch, len(rows), dollars(sum), *out)
		return nil
	case "cert":
		if len(args) < 2 {
			usage()
		}
		fs := flag.NewFlagSet("eap cert", flag.ExitOnError)
		issuer := fs.String("issuer", "", "COMPTIA, CISCO, MICROSOFT or ISC2")
		name := fs.String("name", "", "certification name as it should show")
		fs.Parse(args[2:])
		switch args[1] {
		case "list":
			certs, err := st.Certs(ctx, strings.ToUpper(*issuer), false)
			if err != nil {
				return err
			}
			for _, c := range certs {
				state := "ACTIVE"
				if !c.Active {
					state = "RETIRED"
				}
				fmt.Printf("%-10s %-8s %s\n", c.Issuer, state, c.Name)
			}
			return nil
		case "add", "retire":
			ok := false
			for _, i := range store.CertIssuers {
				ok = ok || i == strings.ToUpper(*issuer)
			}
			if !ok || strings.TrimSpace(*name) == "" {
				return errors.New("-issuer (COMPTIA, CISCO, MICROSOFT or ISC2) and -name are required")
			}
			if err := st.SetCert(ctx, *issuer, *name, args[1] == "add"); err != nil {
				return err
			}
			st.Audit(ctx, "", "", "PDAP-CERT", args[1]+" "+*issuer+" "+*name)
			fmt.Println("ok")
			return nil
		}
	}
	usage()
	return nil
}
