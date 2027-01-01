package receipt

import (
	"fmt"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/store"
)

// LogDoc is a vehicle's printed service log.
type LogDoc struct {
	Company  string
	Location store.Location // where it is printed
	Manager  string
	Vehicle  store.Vehicle
	Plan     store.FleetPlan
	Entries  []store.LogEntry // oldest first
	Operator int
	Env      string
	When     time.Time // printed at, already in the location's zone
}

const logFmt = "%-10s | %-4s | %-48s | %7s"

// ServiceLog prints the log in the 2018 layout (Date | Service Code |
// Description | Miles) ending with XXXX - END OF SERVICE LOG. Routine
// maintenance entries list the tech's checklist under them; people show as
// operator numbers only.
func ServiceLog(d LogDoc) []Page {
	v := d.Vehicle
	nm, nd := v.NextOil(d.Plan)
	next := "NEXT: ROUTINE MAINTENANCE AT " + store.Commas(nm) + " MI"
	if !nd.IsZero() {
		next += " OR " + nd.Format("01/02/2006")
	}
	if b := v.LastBig + d.Plan.BigEvery; b <= d.Plan.BigMax {
		next += " | " + store.BigName(b) + " AT " + store.Commas(b) + " MI"
	}
	tags := "NONE"
	if !v.TagsExpire.IsZero() {
		tags = v.TagsExpire.Format("01/02/2006")
	}
	lines := letterhead(d.Company, d.Location, d.Manager, "VEHICLE SERVICE LOG")
	lines = append(lines,
		lr(fmt.Sprintf("VEHICLE %s   %s   %s", v.ID, v.Describe(), v.Color), "PRINTED "+d.When.Format("01/02/2006 15:04")),
		lr(fmt.Sprintf("VIN %s   PLATE %s", or(v.VIN, "NONE"), or(v.Plate, "NONE")), fmt.Sprintf("OPERATOR: %04d", d.Operator)),
		fmt.Sprintf("STATUS %s %s   HOME %s   GARAGE %s   TAGS EXPIRE %s", v.Status, store.FleetCodes[v.Status],
			v.HomeLocation, v.GarageHub, tags),
		fmt.Sprintf("CURRENT MILES %s", store.Commas(v.Miles)),
		next,
		rule('-'),
		fmt.Sprintf(logFmt, "DATE", "CODE", "DESCRIPTION", "MILES"),
		rule('-'),
	)
	add := func(date, code, desc, miles string) {
		for i, w := range wrap(desc, 48) {
			if i == 0 {
				lines = append(lines, fmt.Sprintf(logFmt, date, code, w, miles))
			} else {
				lines = append(lines, fmt.Sprintf(logFmt, "", "", w, ""))
			}
		}
	}
	for _, e := range d.Entries {
		miles := "N/A"
		if e.Miles >= 0 {
			miles = store.Commas(e.Miles)
		}
		add(e.On.Format("01/02/2006"), e.Code, LogText(e), miles)
		for _, c := range e.Checks {
			add("", "", fmt.Sprintf("  [%s] %s", checkMark(c.Result), c.Item), "")
		}
	}
	add("00/00/0000", "XXXX", "END OF SERVICE LOG", "")
	return paginate(lines, func(p, of int) string {
		return fmt.Sprintf("%s SERVICE LOG | %s | PAGE %d OF %d", v.ID, d.Env, p, of)
	})
}

// LogText is an entry's description with who did it (operator number),
// where, and the cost, as one line of text.
func LogText(e store.LogEntry) string {
	desc := e.Description
	if desc == "" {
		desc = store.FleetCodes[e.Code]
	}
	var extra []string
	switch e.DoneBy {
	case "HUB":
		extra = append(extra, "IN HOUSE")
	case "OUTSIDE":
		extra = append(extra, "OUTSIDE: "+e.Vendor)
	}
	if e.CostCents > 0 {
		extra = append(extra, money(e.CostCents))
	}
	if e.Operator > 0 && e.User != "SYSTEM" {
		extra = append(extra, fmt.Sprintf("OP %04d", e.Operator))
	}
	if e.Code == "AREQ" && e.ClosedBy != 0 {
		extra = append(extra, "DONE")
	}
	if len(extra) > 0 {
		desc += ". " + strings.Join(extra, ", ")
	}
	return desc
}

func checkMark(r string) string {
	switch r {
	case "CHANGED":
		return "CHANGED "
	case "DONE":
		return "DONE    "
	}
	return "NOT DONE"
}
