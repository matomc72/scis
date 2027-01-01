package app

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/matomc72/scis/internal/receipt"
	"github.com/matomc72/scis/internal/store"
	"github.com/matomc72/scis/internal/term"
)

// Transportation department: the 2018 menu plus SERVICE DUE and VIEW
// SERVICE LOG. Hubs service the fleet in house (each vehicle has a garage
// hub); SCIS writes AREQ/AMSG entries nightly (scis fleet check).

func (s *Session) today() time.Time {
	y, m, d := time.Now().In(s.loc.Zone()).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Session) transMenu() error {
	full := s.user.Has("TRANS")
	var items []term.MenuItem
	if full {
		items = []term.MenuItem{
			{Text: "FLEET"},
			{Num: 1, Text: "ADD VEHICLE TO FLEET", Code: "ADDV"},
			{Num: 2, Text: "ADD MILES FOR WEEK", Code: "MILES"},
			{Num: 3, Text: "EDIT VEHICLE ON FLEET", Code: "EDITV"},
			{Num: 4, Text: "SERVICE DUE", Code: "DUE"},
			{Num: 5, Text: "VIEW SERVICE LOG", Code: "LOG"},
			{Text: "NOT BUILT YET"},
			{Num: 6, Text: "ADD A NEW ROUTE", Code: "NB"},
			{Num: 7, Text: "EDIT ROUTES", Code: "NB"},
			{Num: 8, Text: "TRANSPORTATION REPORTS", Code: "NB"},
		}
	} else {
		items = []term.MenuItem{{Text: "FLEET"}, {Num: 1, Text: "ADD MILES FOR WEEK", Code: "MILES"}}
	}
	for {
		note := s.user.JobCode + " " + s.user.JobTitle
		if full {
			if due, err := s.dueList(); err == nil && len(due) > 0 {
				note = fmt.Sprintf("SERVICE DUE: %d ITEM(S) NEED ATTENTION", len(due))
			}
		}
		code, err := (&term.Menu{UI: s.ui, Title: "TRANSPORTATION MENU", Keys: "F1=HELP  F3=EXIT", Items: items, Note: note}).Run()
		if err != nil || code == "" {
			return err
		}
		switch code {
		case "ADDV":
			err = s.addVehicle()
		case "MILES":
			err = s.addMiles()
		case "EDITV":
			if v, e := s.pickVehicle("EDIT VEHICLE - FIND"); e != nil || v == nil {
				err = e
			} else {
				err = s.editVehicle(v.ID)
			}
		case "DUE":
			err = s.serviceDue()
		case "LOG":
			if v, e := s.pickVehicle("SERVICE LOG - FIND"); e != nil || v == nil {
				err = e
			} else {
				err = s.viewLog(v.ID)
			}
		default:
			s.ui.Message("L04I", "THAT OPTION IS NOT BUILT YET")
		}
		if err != nil {
			return err
		}
	}
}

var vehicleIDRe = regexp.MustCompile(`^[A-Z][0-9]{3,6}$`)

func (s *Session) locationChoices(kind string) ([]term.Choice, error) {
	locs, err := s.cfg.Store.Locations(s.ctx)
	if err != nil {
		return nil, err
	}
	var out []term.Choice
	for _, l := range locs {
		if kind != "" && l.Kind != kind {
			continue
		}
		out = append(out, term.Choice{Code: l.Code, Text: trunc(l.Name, 24)})
	}
	return out, nil
}

func (s *Session) defaultHub(hubs []term.Choice) string {
	if s.loc.Kind == "HUB" {
		return s.loc.Code
	}
	if len(hubs) > 0 {
		return hubs[0].Code
	}
	return ""
}

func dateField(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("01/02/06")
}

func parseDateField(v string) time.Time {
	t, err := time.Parse("01/02/06", v)
	if err != nil {
		return time.Time{}
	}
	return t
}

func atoi(v string) int {
	n, _ := strconv.Atoi(strings.ReplaceAll(v, ",", ""))
	return n
}

// entry is a log line written by the signed-on user.
func (s *Session) entry(code, desc string, miles int) store.LogEntry {
	return store.LogEntry{On: s.today(), Code: code, Description: desc, Miles: miles, User: s.user.Username,
		Operator: s.user.OperatorNo}
}

func (s *Session) addVehicle() error {
	locs, err := s.locationChoices("")
	if err != nil {
		s.fail(err)
		return nil
	}
	hubs, err := s.locationChoices("HUB")
	if err != nil {
		s.fail(err)
		return nil
	}
	f := &term.Form{UI: s.ui, Title: "ADD VEHICLE TO FLEET", Keys: "F1=HELP  F3=EXIT  F12=SAVE  ^=BACK", NewRecord: true,
		Fields: []*term.Field{
			{Label: "VEHICLE ID", Width: 7, Required: true, Help: "FLEET NUMBER, E.G. T2680",
				Check: func(v string) *term.Err {
					if !vehicleIDRe.MatchString(v) {
						return &term.Err{Code: "T10E", Text: "VEHICLE ID IS A LETTER AND 3-6 DIGITS, E.G. T2680"}
					}
					return nil
				}},
			{Label: "VIN", Width: 17, Required: true, Check: func(v string) *term.Err {
				if len(v) != 17 {
					return &term.Err{Code: "T11E", Text: "A VIN IS 17 CHARACTERS"}
				}
				return nil
			}},
			{Label: "YEAR", Width: 4, Kind: term.KindDigits, Required: true},
			{Label: "MAKE", Width: 15, Required: true},
			{Label: "MODEL", Width: 20, Required: true},
			{Label: "COLOR", Width: 12, Required: true},
			{Label: "HOME LOCATION", Kind: term.KindChoice, Choices: locs, Value: s.loc.Code, Required: true},
			{Label: "GARAGE HUB", Kind: term.KindChoice, Choices: hubs, Value: s.defaultHub(hubs), Required: true,
				Help: "THE HUB WHOSE GARAGE SERVICES THIS VEHICLE"},
			{Label: "LICENSE PLATE", Width: 12},
			{Label: "COUNTY", Width: 15},
			{Label: "TAGS EXPIRE", Kind: term.KindDate, Width: 8},
			{Label: "INITIAL MILES", Width: 7, Kind: term.KindDigits, Required: true},
		}}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	v := &store.Vehicle{ID: f.Get("VEHICLE ID"), VIN: f.Get("VIN"), Year: atoi(f.Get("YEAR")), Make: f.Get("MAKE"),
		Model: f.Get("MODEL"), Color: f.Get("COLOR"), HomeLocation: f.Get("HOME LOCATION"), GarageHub: f.Get("GARAGE HUB"),
		Plate: f.Get("LICENSE PLATE"), County: f.Get("COUNTY"), TagsExpire: parseDateField(f.Get("TAGS EXPIRE")),
		Miles: atoi(f.Get("INITIAL MILES"))}
	// the 2018 example log: VIDA lines, UNPR, PROS lines, INTM
	e := []store.LogEntry{
		s.entry("VIDA", "VEHICLE VIN: "+v.VIN, -1),
		s.entry("VIDA", "VEHICLE MAKE: "+v.Make, -1),
		s.entry("VIDA", "VEHICLE MODEL: "+v.Model, -1),
		s.entry("VIDA", fmt.Sprintf("VEHICLE YEAR: %d", v.Year), -1),
		s.entry("VIDA", "VEHICLE COLOR: "+v.Color, -1),
		s.entry("VIDA", "VEHICLE ID NUMBER: "+v.ID, -1),
		s.entry("UNPR", "VEHICLE IS UNPROCESSED", -1),
		s.entry("PROS", "HOME LOCATION: "+v.HomeLocation, -1),
		s.entry("PROS", "GARAGE HUB: "+v.GarageHub, -1),
	}
	if v.Plate != "" {
		e = append(e, s.entry("PROS", "LICENSE PLATE: "+v.Plate, -1))
	}
	if v.County != "" {
		e = append(e, s.entry("PROS", "COUNTY OF REGISTRATION: "+v.County, -1))
	}
	if !v.TagsExpire.IsZero() {
		e = append(e, s.entry("PROS", "TAGS EXPIRE: "+v.TagsExpire.Format("01/02/2006"), -1))
	}
	e = append(e, s.entry("INTM", fmt.Sprintf("MILES SET TO %s", store.Commas(v.Miles)), v.Miles))
	if err := s.cfg.Store.CreateVehicle(s.ctx, v, e); err != nil {
		if errors.Is(err, store.ErrExists) {
			s.ui.Message("T04E", "VEHICLE "+v.ID+" IS ALREADY ON THE FLEET")
			return nil
		}
		s.fail(err)
		return nil
	}
	s.audit("VEH-ADD", v.ID)
	s.ui.Message("T09I", "VEHICLE "+v.ID+" ADDED AS UNPR. SET ITS STATUS TO PUT IT IN SERVICE")
	return s.editVehicle(v.ID)
}

// pickVehicle asks for a vehicle ID; blank lists the fleet this location sees.
func (s *Session) pickVehicle(title string) (*store.Vehicle, error) {
	u := s.ui
	for {
		u.Begin(title, "F3=EXIT")
		u.S.Put(6, 3, "ENTER THE FLEET NUMBER (E.G. T2680), OR LEAVE BLANK FOR A LIST.", u.S.Theme().Label)
		q, k, err := u.Prompt("VEHICLE ID:", 7, term.KindUpper)
		if err != nil || k.Is(term.KeyF3) {
			return nil, err
		}
		if q != "" {
			v, err := s.cfg.Store.Vehicle(s.ctx, q)
			if errors.Is(err, store.ErrNotFound) {
				u.Message("T01E", "VEHICLE NOT FOUND")
				continue
			}
			if err != nil {
				s.fail(err)
				continue
			}
			return &v, nil
		}
		all, err := s.cfg.Store.Vehicles(s.ctx, s.loc)
		if err != nil {
			s.fail(err)
			continue
		}
		if len(all) == 0 {
			u.Message("T01E", "NO VEHICLES AT THIS LOCATION")
			continue
		}
		if len(all) > 15 {
			all = all[:15]
		}
		rows := make([]string, len(all))
		for i, v := range all {
			rows[i] = fmt.Sprintf("%-7s %-24s %-4s %-8s %9s", v.ID, trunc(v.Describe(), 24), v.Status,
				strings.ToLower(v.AssignedTo), store.Commas(v.Miles))
		}
		i, err := s.listPick(title, fmt.Sprintf("%-7s %-24s %-4s %-8s %9s", "VEH", "VEHICLE", "STAT", "DRIVER", "MILES"), rows, "")
		if err != nil {
			return nil, err
		}
		if i >= 0 {
			return &all[i], nil
		}
	}
}

func statusChoices() []term.Choice {
	out := make([]term.Choice, len(store.VehicleStatuses))
	for i, c := range store.VehicleStatuses {
		out[i] = term.Choice{Code: c, Text: store.FleetCodes[c]}
	}
	return out
}

var statusText = map[string]string{
	"PRKD": "WAITING FOR ASSIGNMENT",
	"OSRV": "REMOVED FROM SERVICE",
	"TOTL": "VEHICLE TOTALED",
	"AUCT": "VEHICLE TO BE AUCTIONED OFF THE FLEET",
	"SOLD": "VEHICLE SOLD OFF THE FLEET",
	"RETR": "VEHICLE RETIRED FROM FLEET",
	"UNPR": "VEHICLE IS UNPROCESSED",
}

func live(st string) bool { return st == "PRKD" || st == "ASGN" || st == "LOAN" }

// editVehicle is EDIT VEHICLE ON FLEET: numbered lines with CHANGE WHICH
// LINE; every change writes the matching 2018 service-log entry.
func (s *Session) editVehicle(id string) error {
	for {
		v, err := s.cfg.Store.Vehicle(s.ctx, id)
		if err != nil {
			s.ui.Message("T01E", "VEHICLE NOT FOUND")
			return nil
		}
		plan, err := s.cfg.Store.FleetPlan(s.ctx)
		if err != nil {
			s.fail(err)
			return nil
		}
		locs, _ := s.locationChoices("")
		hubs, _ := s.locationChoices("HUB")
		log, _ := s.cfg.Store.VehicleLog(s.ctx, v.ID)
		oilMi, oilMo := "", ""
		if v.OilMiles > 0 {
			oilMi = fmt.Sprint(v.OilMiles)
		}
		if v.OilMonths > 0 {
			oilMo = fmt.Sprint(v.OilMonths)
		}
		f := &term.Form{UI: s.ui, Title: "EDIT VEHICLE " + v.ID, LabelW: 16,
			Keys: "F3=EXIT F6=PRINT LOG F7=SERVICE ENTRY F8=REQUEST F9=LOG F12=SAVE",
			Fields: []*term.Field{
				{Label: "VEHICLE ID", Value: v.ID, ReadOnly: true},
				{Label: "VIN", Width: 17, Value: v.VIN, Required: true},
				{Label: "YEAR", Width: 4, Kind: term.KindDigits, Value: fmt.Sprint(v.Year)},
				{Label: "MAKE", Width: 15, Value: v.Make},
				{Label: "MODEL", Width: 20, Value: v.Model},
				{Label: "COLOR", Width: 12, Value: v.Color},
				{Label: "STATUS", Kind: term.KindChoice, Choices: statusChoices(), Value: v.Status, Required: true},
				{Label: "ASSIGNED TO", Width: 12, Value: strings.ToLower(v.AssignedTo), Kind: term.KindText,
					Help:   "LOGON ID OF THE DRIVER (ASGN OR LOAN)",
					Hidden: func(f *term.Form) bool { st := f.Get("STATUS"); return st != "ASGN" && st != "LOAN" }},
				{Label: "HOME LOCATION", Kind: term.KindChoice, Choices: locs, Value: v.HomeLocation},
				{Label: "GARAGE HUB", Kind: term.KindChoice, Choices: hubs, Value: v.GarageHub},
				{Label: "LICENSE PLATE", Width: 12, Value: v.Plate},
				{Label: "COUNTY", Width: 15, Value: v.County},
				{Label: "TAGS EXPIRE", Kind: term.KindDate, Width: 8, Value: dateField(v.TagsExpire)},
				{Label: "CURRENT MILES", Value: store.Commas(v.Miles), ReadOnly: true},
				{Label: "OIL EVERY MILES", Width: 6, Kind: term.KindDigits, Value: oilMi,
					Help: fmt.Sprintf("BLANK = FLEET PLAN (%s MI)", store.Commas(plan.OilMiles))},
				{Label: "OIL EVERY MONTHS", Width: 2, Kind: term.KindDigits, Value: oilMo,
					Help: fmt.Sprintf("BLANK = FLEET PLAN (%d MONTHS)", plan.OilMonths)},
			}}
		f.Extra = func(f *term.Form) { s.drawVehiclePanel(v, plan, log) }
		f.Validate = func(f *term.Form) *term.Err {
			st := f.Get("STATUS")
			if (st == "ASGN" || st == "LOAN") && f.Get("ASSIGNED TO") == "" {
				return &term.Err{Code: "T08E", Text: "ENTER THE DRIVER'S LOGON ID ON ASSIGNED TO"}
			}
			return nil
		}
		f.OnKey = func(f *term.Form, k term.Key) (bool, error) {
			return k.Code == term.KeyF6 || k.Code == term.KeyF7 || k.Code == term.KeyF8 || k.Code == term.KeyF9, nil
		}
		before := snapshot(f)
		res, k, err := f.Run()
		if err != nil {
			return err
		}
		changed := snapshot(f) != before
		if res == term.Exited {
			if changed {
				ok, err := s.ui.Confirm("MD02W LEAVE WITHOUT SAVING?")
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			return nil
		}
		if res == term.Accepted {
			if changed {
				if err := s.saveVehicleForm(v, f); err != nil {
					return err
				}
			}
			continue
		}
		switch k.Code {
		case term.KeyF6:
			err = s.printLog(v.ID)
		case term.KeyF7:
			err = s.addServiceEntry(v.ID)
		case term.KeyF8:
			err = s.requestService(v, "")
		case term.KeyF9:
			err = s.viewLog(v.ID)
		}
		if err != nil {
			return err
		}
	}
}

// drawVehiclePanel shows the plan, what's due and the last log lines beside
// the vehicle's numbered lines.
func (s *Session) drawVehiclePanel(v store.Vehicle, plan store.FleetPlan, log []store.LogEntry) {
	u := s.ui
	t := u.S.Theme()
	const c = 46
	u.S.Put(5, c, "MAINTENANCE PLAN", t.Title)
	nm, nd := v.NextOil(plan)
	mi, mo := v.Interval(plan)
	u.S.Put(6, c, fmt.Sprintf("RMAN EVERY %s MI/%d MO", store.Commas(mi), mo), t.Label)
	next := "NEXT " + store.Commas(nm)
	if !nd.IsZero() {
		next += " OR " + nd.Format("01/02/06")
	}
	u.S.Put(7, c, next, t.Value)
	if b := v.LastBig + plan.BigEvery; b <= plan.BigMax {
		u.S.Put(8, c, fmt.Sprintf("%s AT %s MI", store.BigName(b), store.Commas(b)), t.Value)
	}
	row := 9
	for _, d := range v.Due(plan, s.today(), lastMLEU(log)) {
		if row > 11 {
			break
		}
		attr := t.Warning
		if d.Status != "DUE SOON" {
			attr = t.Flag
		}
		u.S.Put(row, c, trunc(d.Status+": "+d.What, 34), attr)
		row++
	}
	u.S.Put(13, c, "LAST LOG ENTRIES", t.Title)
	start := len(log) - 6
	if start < 0 {
		start = 0
	}
	for i, e := range log[start:] {
		u.S.Put(14+i, c, trunc(fmt.Sprintf("%s %s %s", e.On.Format("01/02"), e.Code, receipt.LogText(e)), 34), t.Label)
	}
}

func lastMLEU(log []store.LogEntry) time.Time {
	var t time.Time
	for _, e := range log {
		if e.Code == "MLEU" && e.On.After(t) {
			t = e.On
		}
	}
	return t
}

func (s *Session) saveVehicleForm(v store.Vehicle, f *term.Form) error {
	old := v
	var e []store.LogEntry
	var closeKeys []string
	vid := func(label, was, now string) {
		if was != now {
			e = append(e, s.entry("VIDC", fmt.Sprintf("VEHICLE %s: %s TO %s", label, or(was, "NONE"), or(now, "NONE")), -1))
		}
	}
	v.VIN, v.Year, v.Make, v.Model, v.Color = f.Get("VIN"), atoi(f.Get("YEAR")), f.Get("MAKE"), f.Get("MODEL"), f.Get("COLOR")
	vid("VIN", old.VIN, v.VIN)
	vid("YEAR", fmt.Sprint(old.Year), fmt.Sprint(v.Year))
	vid("MAKE", old.Make, v.Make)
	vid("MODEL", old.Model, v.Model)
	vid("COLOR", old.Color, v.Color)

	// status and assignment
	v.Status = f.Get("STATUS")
	newDriver := ""
	if v.Status == "ASGN" || v.Status == "LOAN" {
		newDriver = strings.ToUpper(f.Get("ASSIGNED TO"))
	}
	var driver store.User
	if newDriver != "" {
		var err error
		driver, err = s.cfg.Store.User(s.ctx, newDriver)
		if err != nil || !driver.Active {
			s.ui.Message("T08E", "NO ACTIVE USER WITH THAT LOGON ID")
			return nil
		}
	}
	if (old.Status == "UNPR" || old.Status == "OSRV") && live(v.Status) {
		txt := "PLACED INTO SERVICE " + s.today().Format("01/02/2006")
		if old.Status == "OSRV" {
			txt = "RETURNED TO SERVICE " + s.today().Format("01/02/2006")
		}
		e = append(e, s.entry("ISRV", txt, v.Miles))
		if v.InServiceOn.IsZero() {
			v.InServiceOn = s.today()
		}
	}
	if old.AssignedTo != "" && (old.AssignedTo != newDriver || old.Status != v.Status) {
		if u, err := s.cfg.Store.User(s.ctx, old.AssignedTo); err == nil {
			e = append(e, s.entry("USGN", fmt.Sprintf("VEHICLE UNASSIGNED FROM OPERATOR %04d", u.OperatorNo), v.Miles))
		} else {
			e = append(e, s.entry("USGN", "VEHICLE UNASSIGNED", v.Miles))
		}
	}
	if old.Status != v.Status || old.AssignedTo != newDriver {
		switch v.Status {
		case "ASGN":
			e = append(e, s.entry("ASGN", fmt.Sprintf("VEHICLE ASSIGNED TO: %s - OPERATOR %04d", v.HomeLocation, driver.OperatorNo), v.Miles))
		case "LOAN":
			e = append(e, s.entry("LOAN", fmt.Sprintf("LOANER VEHICLE, WITH OPERATOR %04d", driver.OperatorNo), v.Miles))
		default:
			if old.Status != v.Status {
				e = append(e, s.entry(v.Status, statusText[v.Status], v.Miles))
			}
		}
		v.AssignedTo = newDriver
		v.AssignedOn = time.Time{}
		if newDriver != "" {
			v.AssignedOn = s.today()
		}
	}
	if !live(v.Status) && v.Status != "UNPR" && v.Status != "OSRV" && old.Status != v.Status {
		ok, err := s.ui.Confirm("THIS TAKES " + v.ID + " OFF THE FLEET (" + v.Status + "). CONTINUE?")
		if err != nil || !ok {
			return err
		}
	}

	// processing info
	pros := func(label, was, now string) {
		if was != now {
			e = append(e, s.entry("PROS", label+": "+or(now, "NONE"), v.Miles))
		}
	}
	v.HomeLocation, v.GarageHub, v.Plate, v.County = f.Get("HOME LOCATION"), f.Get("GARAGE HUB"), f.Get("LICENSE PLATE"), f.Get("COUNTY")
	pros("HOME LOCATION", old.HomeLocation, v.HomeLocation)
	pros("GARAGE HUB", old.GarageHub, v.GarageHub)
	pros("LICENSE PLATE", old.Plate, v.Plate)
	pros("COUNTY OF REGISTRATION", old.County, v.County)
	v.TagsExpire = parseDateField(f.Get("TAGS EXPIRE"))
	if !v.TagsExpire.Equal(old.TagsExpire) {
		txt := "NONE"
		if !v.TagsExpire.IsZero() {
			txt = v.TagsExpire.Format("01/02/2006")
		}
		e = append(e, s.entry("PROS", "TAGS RENEWED. EXPIRE "+txt, v.Miles))
		closeKeys = append(closeKeys, "TAGS:")
	}
	v.OilMiles, v.OilMonths = atoi(f.Get("OIL EVERY MILES")), atoi(f.Get("OIL EVERY MONTHS"))
	if v.OilMiles != old.OilMiles || v.OilMonths != old.OilMonths {
		plan, _ := s.cfg.Store.FleetPlan(s.ctx)
		mi, mo := v.Interval(plan)
		txt := fmt.Sprintf("MAINTENANCE PLAN: EVERY %s MI OR %d MONTHS", store.Commas(mi), mo)
		if v.OilMiles == 0 && v.OilMonths == 0 {
			txt += " (FLEET PLAN)"
		}
		e = append(e, s.entry("INFO", txt, v.Miles))
	}
	if len(e) == 0 {
		return nil
	}
	if err := s.cfg.Store.SaveVehicle(s.ctx, v, e, closeKeys); err != nil {
		s.fail(err)
		return nil
	}
	s.audit("VEH-CHG", v.ID)
	s.ui.Message("MD04I", "INFORMATION SAVED")
	return nil
}

var checkChoices = []term.Choice{{Code: "DONE"}, {Code: "CHANGED"}, {Code: "NOT DONE"}}

// addServiceEntry is a tech logging work: a 2018 code, miles, who did it
// (in house at the garage hub, or an outside shop with the reason) and the
// cost. Routine maintenance adds the checklist; saving closes the AREQ.
func (s *Session) addServiceEntry(id string) error {
	v, err := s.cfg.Store.Vehicle(s.ctx, id)
	if err != nil {
		s.ui.Message("T01E", "VEHICLE NOT FOUND")
		return nil
	}
	codes := make([]term.Choice, len(store.ServiceCodes))
	for i, c := range store.ServiceCodes {
		codes[i] = term.Choice{Code: c, Text: store.FleetCodes[c]}
	}
	doneBy := []term.Choice{{Code: "HUB", Text: "IN HOUSE AT " + v.GarageHub}, {Code: "OUTSIDE", Text: "OUTSIDE SHOP"}}
	f := &term.Form{UI: s.ui, Title: "ADD SERVICE ENTRY " + v.ID, Keys: "F1=HELP  F3=CANCEL  F12=SAVE  ^=BACK", NewRecord: true,
		Fields: []*term.Field{
			{Label: "VEHICLE", Value: v.ID + " " + v.Describe(), ReadOnly: true},
			{Label: "DATE", Value: s.today().Format("01/02/2006"), ReadOnly: true},
			{Label: "SERVICE CODE", Kind: term.KindChoice, Choices: codes, Value: "RMAN", Required: true},
			{Label: "DESCRIPTION", Width: 55, Help: "MJRW, MIRR, PANT AND LGHT NEED A DESCRIPTION (LGHT: WHERE)"},
			{Label: "MILES", Width: 7, Kind: term.KindDigits, Value: fmt.Sprint(v.Miles), Required: true},
			{Label: "DONE BY", Kind: term.KindChoice, Choices: doneBy, Value: "HUB", Required: true,
				Help: "HUB GARAGES DO FLEET WORK IN HOUSE. OUTSIDE SHOPS ONLY WITH A REASON"},
			{Label: "OUTSIDE SHOP/WHY", Width: 50, Hidden: func(f *term.Form) bool { return f.Get("DONE BY") != "OUTSIDE" },
				Help: "SHOP NAME AND WHY, E.G. ACME TOWING - BROKE DOWN 80 MI FROM HUB"},
			{Label: "COST", Width: 10, Kind: term.KindMoney},
		}}
	f.Validate = func(f *term.Form) *term.Err {
		if store.NeedsDescription[f.Get("SERVICE CODE")] && f.Get("DESCRIPTION") == "" {
			return &term.Err{Code: "T03E", Text: f.Get("SERVICE CODE") + " NEEDS A DESCRIPTION OF THE WORK"}
		}
		if atoi(f.Get("MILES")) < v.Miles {
			return &term.Err{Code: "T02E", Text: "MILES CAN'T BE LOWER THAN " + store.Commas(v.Miles)}
		}
		if f.Get("DONE BY") == "OUTSIDE" && f.Get("OUTSIDE SHOP/WHY") == "" {
			return &term.Err{Code: "T07E", Text: "AN OUTSIDE SHOP NEEDS THE SHOP NAME AND THE REASON"}
		}
		return nil
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	code := f.Get("SERVICE CODE")
	miles := atoi(f.Get("MILES"))
	cost, _ := term.ParseMoney(or(strings.ReplaceAll(f.Get("COST"), ",", ""), "0"))
	en := s.entry(code, f.Get("DESCRIPTION"), miles)
	en.DoneBy, en.CostCents = f.Get("DONE BY"), cost
	if en.DoneBy == "OUTSIDE" {
		en.Vendor = f.Get("OUTSIDE SHOP/WHY")
	}
	var closeKeys []string
	switch {
	case code == "RMAN":
		checks, ok, err := s.routineChecklist(v)
		if err != nil || !ok {
			return err
		}
		en.Checks = checks
		if en.Description == "" {
			en.Description = "ROUTINE MAINTENANCE"
		}
		v.LastOilMiles, v.LastOilOn = miles, s.today()
		closeKeys = append(closeKeys, "OIL")
	case code == "M50K" || code == "M100" || code == "M150" || code == "M200" || code == "M250":
		m := 50000
		if code != "M50K" {
			m = atoi(code[1:]) * 1000
		}
		if m > v.LastBig {
			v.LastBig = m
		}
		closeKeys = append(closeKeys, code)
	}
	if miles > v.Miles {
		v.Miles = miles
	}
	if err := s.cfg.Store.SaveVehicle(s.ctx, v, []store.LogEntry{en}, closeKeys); err != nil {
		s.fail(err)
		return nil
	}
	s.audit("VEH-SVC", v.ID+" "+code)
	s.ui.Message("T09I", code+" SAVED ON "+v.ID)
	return nil
}

// routineChecklist: every item marked DONE, CHANGED or NOT DONE.
func (s *Session) routineChecklist(v store.Vehicle) ([]store.Check, bool, error) {
	fields := make([]*term.Field, len(store.RoutineChecklist))
	for i, item := range store.RoutineChecklist {
		fields[i] = &term.Field{Label: item, Kind: term.KindChoice, Choices: checkChoices, Required: true}
	}
	f := &term.Form{UI: s.ui, Title: "ROUTINE MAINTENANCE " + v.ID, LabelW: 24, NewRecord: true,
		Keys: "F1=HELP  F3=CANCEL  F12=SAVE  ^=BACK", Fields: fields}
	f.Extra = func(f *term.Form) {
		s.ui.S.Put(17, 3, "MARK EACH ITEM DONE, CHANGED OR NOT DONE (D, C OR N).", s.ui.S.Theme().Label)
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return nil, false, err
	}
	out := make([]store.Check, len(fields))
	for i, fl := range fields {
		out[i] = store.Check{Item: fl.Label, Result: fl.Value}
	}
	return out, true, nil
}

// addMiles is ADD MILES FOR WEEK: the driver's odometer, due Saturday morning.
func (s *Session) addMiles() error {
	mine, err := s.cfg.Store.VehiclesAssignedTo(s.ctx, s.user.Username)
	if err != nil {
		s.fail(err)
		return nil
	}
	var v *store.Vehicle
	switch {
	case len(mine) == 1:
		v = &mine[0]
	case len(mine) > 1:
		rows := make([]string, len(mine))
		for i, m := range mine {
			rows[i] = fmt.Sprintf("%-7s %-30s %9s", m.ID, m.Describe(), store.Commas(m.Miles))
		}
		i, err := s.listPick("ADD MILES FOR WEEK", fmt.Sprintf("%-7s %-30s %9s", "VEH", "VEHICLE", "MILES"), rows, "")
		if err != nil || i < 0 {
			return err
		}
		v = &mine[i]
	case s.user.Has("TRANS"):
		v, err = s.pickVehicle("ADD MILES FOR WEEK - FIND")
		if err != nil || v == nil {
			return err
		}
	default:
		s.ui.Message("T01E", "NO VEHICLE IS ASSIGNED TO YOU")
		return nil
	}
	week := s.today()
	if week.Weekday() != time.Saturday {
		week = store.LastSaturday(week)
	}
	f := &term.Form{UI: s.ui, Title: "ADD MILES FOR WEEK", Keys: "F1=HELP  F3=EXIT  F12=SAVE", NewRecord: true,
		Fields: []*term.Field{
			{Label: "VEHICLE", Value: v.ID + " " + v.Describe(), ReadOnly: true},
			{Label: "WEEK ENDING", Value: week.Format("01/02/2006") + " (DUE SATURDAY MORNING)", ReadOnly: true},
			{Label: "LAST MILES", Value: store.Commas(v.Miles), ReadOnly: true},
			{Label: "ODOMETER NOW", Width: 7, Kind: term.KindDigits, Required: true},
		}}
	f.Validate = func(f *term.Form) *term.Err {
		if atoi(f.Get("ODOMETER NOW")) < v.Miles {
			return &term.Err{Code: "T02E", Text: "MILES CAN'T BE LOWER THAN " + store.Commas(v.Miles)}
		}
		return nil
	}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	miles := atoi(f.Get("ODOMETER NOW"))
	if miles-v.Miles > 3000 {
		ok, err := s.ui.Confirm(fmt.Sprintf("T05W %s MILES IN A WEEK. IS THAT RIGHT?", store.Commas(miles-v.Miles)))
		if err != nil || !ok {
			return err
		}
	}
	nv := *v
	nv.Miles = miles
	en := s.entry("MLEU", fmt.Sprintf("MILEAGE UPDATE: %s (WEEK ENDING %s)", store.Commas(miles), week.Format("01/02/2006")), miles)
	if err := s.cfg.Store.SaveVehicle(s.ctx, nv, []store.LogEntry{en}, nil); err != nil {
		s.fail(err)
		return nil
	}
	s.audit("VEH-MILES", v.ID)
	s.ui.Message("T09I", "MILES SAVED FOR "+v.ID)
	return nil
}

type dueRow struct {
	v store.Vehicle
	d store.DueItem
}

func (s *Session) dueList() ([]dueRow, error) {
	plan, err := s.cfg.Store.FleetPlan(s.ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.cfg.Store.Vehicles(s.ctx, s.loc)
	if err != nil {
		return nil, err
	}
	rank := map[string]int{"OVERDUE": 0, "MISSING": 1, "DUE SOON": 2}
	var out []dueRow
	for _, v := range all {
		last, err := s.cfg.Store.LastMileage(s.ctx, v.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range v.Due(plan, s.today(), last) {
			out = append(out, dueRow{v, d})
		}
	}
	// overdue first, then missing miles, then due soon (stable within)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && rank[out[j].d.Status] < rank[out[j-1].d.Status]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// serviceDue lists what the fleet this location sees needs, worked out live
// from the same rules as the nightly check.
func (s *Session) serviceDue() error {
	u := s.ui
	for {
		rows, err := s.dueList()
		if err != nil {
			s.fail(err)
			return nil
		}
		u.Begin("SERVICE DUE", "F3=EXIT  F7=REQUEST SERVICE (SREQ)  F9=SERVICE LOG")
		t := u.S.Theme()
		u.S.Put(4, 1, fmt.Sprintf("%-3s %-7s %-5s %-8s %7s  %-22s %-11s %s", "#", "VEH", "LOC", "DRIVER", "MILES", "SERVICE DUE", "DUE AT/ON", "STATUS"), t.Title)
		if len(rows) == 0 {
			u.S.Put(6, 3, "NOTHING IS DUE. ALL VEHICLES ARE UP TO DATE.", t.Info)
		}
		shown := rows
		if len(shown) > 14 {
			shown = shown[:14]
			u.S.Put(20, 3, fmt.Sprintf("%d MORE NOT SHOWN", len(rows)-14), t.Warning)
		}
		for i, r := range shown {
			at := ""
			switch {
			case r.d.DueMiles > 0 && !r.d.DueOn.IsZero():
				at = store.Commas(r.d.DueMiles) + " " + r.d.DueOn.Format("01/02")
			case r.d.DueMiles > 0:
				at = store.Commas(r.d.DueMiles) + " MI"
			default:
				at = r.d.DueOn.Format("01/02/06")
			}
			line := fmt.Sprintf("%-3d %-7s %-5s %-8s %7s  %-22s %-11s ", i+1, r.v.ID, trunc(r.v.HomeLocation, 5),
				trunc(strings.ToLower(r.v.AssignedTo), 8), store.Commas(r.v.Miles), trunc(r.d.What, 22), trunc(at, 11))
			u.S.Put(5+i, 1, line, t.Value)
			attr := t.Warning
			if r.d.Status != "DUE SOON" {
				attr = t.Flag
			}
			u.S.Put(5+i, 1+len(line), r.d.Status, attr)
		}
		v, k, err := u.Prompt("LINE NUMBER (OPENS THE VEHICLE):", 3, term.KindDigits)
		if err != nil {
			return err
		}
		if k.Is(term.KeyF3) || (v == "" && k.Is(term.KeyEnter)) {
			return nil
		}
		n := atoi(v)
		if (k.Is(term.KeyF7) || k.Is(term.KeyF9)) && v == "" {
			nv, _, err := u.Prompt("WHICH LINE?", 3, term.KindDigits)
			if err != nil {
				return err
			}
			n = atoi(nv)
		}
		if n < 1 || n > len(shown) {
			u.Message("F01E", "INVALID LINE NUMBER")
			continue
		}
		r := shown[n-1]
		switch {
		case k.Is(term.KeyF7):
			err = s.requestService(r.v, r.d.Code)
		case k.Is(term.KeyF9):
			err = s.viewLog(r.v.ID)
		default:
			err = s.editVehicle(r.v.ID)
		}
		if err != nil {
			return err
		}
	}
}

// requestService writes an SREQ: the work is booked at the vehicle's garage
// hub (hubs do fleet work in house).
func (s *Session) requestService(v store.Vehicle, code string) error {
	if code == "" || code == "MLEU" || code == "PROS" {
		code = "RMAN"
	}
	codes := make([]term.Choice, len(store.ServiceCodes))
	for i, c := range store.ServiceCodes {
		codes[i] = term.Choice{Code: c, Text: store.FleetCodes[c]}
	}
	f := &term.Form{UI: s.ui, Title: "REQUEST SERVICE " + v.ID, Keys: "F1=HELP  F3=CANCEL  F12=SAVE", NewRecord: true,
		Fields: []*term.Field{
			{Label: "VEHICLE", Value: v.ID + " " + v.Describe(), ReadOnly: true},
			{Label: "GARAGE HUB", Value: v.GarageHub, ReadOnly: true},
			{Label: "SERVICE", Kind: term.KindChoice, Choices: codes, Value: code, Required: true},
			{Label: "DATE WANTED", Kind: term.KindDate, Width: 8, Required: true, Value: s.today().AddDate(0, 0, 1).Format("01/02/06")},
			{Label: "NOTE", Width: 50},
		}}
	res, _, err := f.Run()
	if err != nil || res != term.Accepted {
		return err
	}
	when := parseDateField(f.Get("DATE WANTED"))
	desc := fmt.Sprintf("REQUESTS %s ON %s AT GARAGE %s", store.FleetCodes[f.Get("SERVICE")], when.Format("01/02/2006"), v.GarageHub)
	if n := f.Get("NOTE"); n != "" {
		desc += ". " + n
	}
	en := s.entry("SREQ", desc, v.Miles)
	en.VehicleID = v.ID
	if err := s.cfg.Store.AppendLog(s.ctx, []store.LogEntry{en}); err != nil {
		s.fail(err)
		return nil
	}
	s.audit("VEH-SREQ", v.ID)
	s.ui.Message("T09I", "SERVICE REQUESTED AT "+v.GarageHub)
	return nil
}

// viewLog shows the service log, newest page first; F7/F8 page back and
// forward, F6 prints it.
func (s *Session) viewLog(id string) error {
	u := s.ui
	const per = 15
	page := -1 // -1 = last page
	for {
		log, err := s.cfg.Store.VehicleLog(s.ctx, id)
		if err != nil {
			s.fail(err)
			return nil
		}
		pages := (len(log) + per - 1) / per
		if pages == 0 {
			pages = 1
		}
		if page < 0 || page >= pages {
			page = pages - 1
		}
		u.Begin("SERVICE LOG "+strings.ToUpper(id), "F3=EXIT  F6=PRINT  F7=OLDER  F8=NEWER")
		t := u.S.Theme()
		u.S.Put(4, 1, fmt.Sprintf("%-8s %-4s  %-55s %8s", "DATE", "CODE", "DESCRIPTION", "MILES"), t.Title)
		end := (page + 1) * per
		if end > len(log) {
			end = len(log)
		}
		for i, e := range log[page*per : end] {
			miles := "N/A"
			if e.Miles >= 0 {
				miles = store.Commas(e.Miles)
			}
			attr := t.Value
			if e.Code == "AMSG" || (e.Code == "AREQ" && e.ClosedBy == 0) {
				attr = t.Warning
			}
			u.S.Put(5+i, 1, fmt.Sprintf("%-8s %-4s  %-55s %8s", e.On.Format("01/02/06"), e.Code, trunc(receipt.LogText(e), 55), miles), attr)
		}
		if page == pages-1 {
			u.S.Put(5+end-page*per, 1, "00/00/00 XXXX  END OF SERVICE LOG", t.Label)
		}
		u.S.Put(21, 60, fmt.Sprintf("PAGE %d OF %d", page+1, pages), t.Label)
		_, k, err := u.Prompt("F7/F8 TO PAGE, F6 TO PRINT, F3 TO EXIT:", 1, term.KindUpper)
		if err != nil {
			return err
		}
		switch {
		case k.Is(term.KeyF3), k.Is(term.KeyEnter):
			return nil
		case k.Is(term.KeyF7):
			if page > 0 {
				page--
			}
		case k.Is(term.KeyF8):
			page++
		case k.Is(term.KeyF6):
			if err := s.printLog(id); err != nil {
				return err
			}
		}
	}
}

// printLog spools the full service log as plain ASCII.
func (s *Session) printLog(id string) error {
	v, err := s.cfg.Store.Vehicle(s.ctx, id)
	if err != nil {
		s.ui.Message("T01E", "VEHICLE NOT FOUND")
		return nil
	}
	log, err := s.cfg.Store.VehicleLog(s.ctx, id)
	if err != nil {
		s.fail(err)
		return nil
	}
	plan, _ := s.cfg.Store.FleetPlan(s.ctx)
	mgr, _ := s.cfg.Store.ManagerName(s.ctx, s.loc)
	pages := receipt.ServiceLog(receipt.LogDoc{Company: s.cfg.Company, Location: s.loc, Manager: mgr, Vehicle: v,
		Plan: plan, Entries: log, Operator: s.user.OperatorNo, Env: s.env, When: time.Now().In(s.loc.Zone())})
	where, err := s.spool("LOG-"+v.ID, pages)
	if err != nil {
		s.fail(err)
		return nil
	}
	s.audit("VEH-PRINT", v.ID)
	s.ui.Message("MD04I", trunc("SERVICE LOG PRINTED TO "+where, 70))
	return nil
}
