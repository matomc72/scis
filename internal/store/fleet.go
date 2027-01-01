package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Fleet service codes, kept exactly from the 2018 list (SCIS Functions
// Document, "Transportation codes for services").
var FleetCodes = map[string]string{
	"ISRV": "IN-SERVICE",
	"MLEU": "MILEAGE UPDATE",
	"RMAN": "ROUTINE MAINTENANCE",
	"BRKF": "BRAKE REPAIR FRONT",
	"BRKR": "BRAKE REPAIR REAR",
	"BRKA": "BRAKE REPAIR FRONT AND REAR",
	"FLTR": "FILTER CHANGE",
	"MJRW": "MAJOR REPAIRS",
	"CLSN": "COLLISION REPAIR",
	"PANT": "PAINT WORK",
	"OSRV": "OUT-OF-SERVICE",
	"ASGN": "ASSIGNED",
	"USGN": "UNASSIGNED",
	"LOAN": "LOANER VEHICLE",
	"MISC": "MISCELLANEOUS INFORMATION",
	"INFO": "GENERAL INFORMATION",
	"LGHT": "LIGHT BULB CHANGE",
	"AUCT": "AUCTIONED OFF THE FLEET",
	"SOLD": "SOLD OFF THE FLEET",
	"UNPR": "UNPROCESSED",
	"M50K": "50,000 MILE MAINTENANCE",
	"M100": "100,000 MILE MAINTENANCE",
	"M150": "150,000 MILE MAINTENANCE",
	"M200": "200,000 MILE MAINTENANCE",
	"M250": "250,000 MILE MAINTENANCE",
	"PRKD": "PARKED, AWAITING ASSIGNMENT",
	"TOTL": "TOTALED",
	"MIRR": "MINOR REPAIRS",
	"VIDA": "VEHICLE ID INFORMATION ADDED",
	"VIDC": "VEHICLE ID INFORMATION CHANGED",
	"VIDD": "VEHICLE ID INFORMATION DELETED",
	"SREQ": "SERVICE REQUEST",
	"AREQ": "AUTOMATIC SERVICE REQUEST",
	"AMSG": "AUTOMATIC MESSAGE FROM SCIS",
	"OPRT": "PARTS ORDERED",
	"INTM": "INITIAL MILES",
	"PROS": "PROCESSING INFORMATION",
	"RETR": "RETIRED FROM FLEET",
	"XXXX": "END OF SERVICE LOG",
}

// ServiceCodes are the ones a tech picks on ADD SERVICE ENTRY; the rest are
// written by SCIS itself (status changes, VIDA, AREQ, MLEU ...).
var ServiceCodes = []string{"RMAN", "BRKF", "BRKR", "BRKA", "FLTR", "MJRW", "MIRR", "CLSN", "PANT", "LGHT",
	"M50K", "M100", "M150", "M200", "M250", "OPRT", "MISC", "INFO"}

// NeedsDescription: the 2018 list says these "must type description".
var NeedsDescription = map[string]bool{"MJRW": true, "MIRR": true, "PANT": true, "LGHT": true}

// RoutineChecklist appears on every RMAN entry for the tech to mark DONE,
// CHANGED or NOT DONE (owner, 2026-12-31: part of routine maintenance).
var RoutineChecklist = []string{
	"OIL AND FILTER",
	"TIRE ROTATION",
	"TIRE PRESSURE AND TREAD",
	"AIR FILTER",
	"CABIN FILTER",
	"WIPER BLADES",
	"FLUIDS TOPPED OFF",
	"BRAKE INSPECTION",
	"LIGHTS",
	"BATTERY AND BELTS",
	"MULTI-POINT INSPECTION",
}

// Vehicle statuses (the 2018 status codes a vehicle can sit in).
var VehicleStatuses = []string{"UNPR", "PRKD", "ASGN", "LOAN", "OSRV", "TOTL", "AUCT", "SOLD", "RETR"}

// activeStatus: vehicles SCIS checks for maintenance.
func activeStatus(s string) bool { return s == "PRKD" || s == "ASGN" || s == "LOAN" }

type FleetPlan struct {
	OilMiles, OilMonths int
	WarnMiles, WarnDays int
	BigEvery, BigMax    int
	BigWarnMiles        int
	TagWarnDays         int
}

type Vehicle struct {
	ID, VIN                 string
	Year                    int
	Make, Model, Color      string
	Status                  string
	HomeLocation, GarageHub string
	AssignedTo              string
	AssignedOn              time.Time
	Plate, County           string
	TagsExpire              time.Time
	Miles                   int
	InServiceOn             time.Time
	LastOilMiles            int
	LastOilOn               time.Time
	LastBig                 int
	OilMiles, OilMonths     int // 0 = fleet plan
}

func (v Vehicle) Describe() string {
	return strings.TrimSpace(fmt.Sprintf("%d %s %s", v.Year, v.Make, v.Model))
}

// LogEntry is one line of a vehicle's service log.
type LogEntry struct {
	ID          int64
	VehicleID   string
	On          time.Time // date in the home location's zone
	Code        string
	Description string
	Miles       int // -1 = N/A
	User        string
	Operator    int
	DoneBy      string // HUB or OUTSIDE (service entries)
	Vendor      string
	CostCents   int64
	Key         string // AREQ/AMSG due key
	ClosedBy    int64
	Checks      []Check
}

type Check struct{ Item, Result string }

// DueItem is something a vehicle needs, worked out from the plan.
type DueItem struct {
	Key      string // OIL, M100, TAGS:2027-08-11, MLEU:2026-12-26
	Code     string // RMAN, M100, PROS, MLEU
	What     string
	DueMiles int       // 0 = not by miles
	DueOn    time.Time // zero = not by date
	Status   string    // OVERDUE, DUE SOON, MISSING
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Interval returns the vehicle's own plan where set, else the fleet plan.
func (v Vehicle) Interval(p FleetPlan) (miles, months int) {
	miles, months = p.OilMiles, p.OilMonths
	if v.OilMiles > 0 {
		miles = v.OilMiles
	}
	if v.OilMonths > 0 {
		months = v.OilMonths
	}
	return
}

// NextOil is when routine maintenance is next due: at these miles or on
// this date, whichever comes first.
func (v Vehicle) NextOil(p FleetPlan) (int, time.Time) {
	miles, months := v.Interval(p)
	base := v.LastOilOn
	if base.IsZero() {
		base = v.InServiceOn
	}
	var on time.Time
	if !base.IsZero() {
		on = dateOnly(base).AddDate(0, months, 0)
	}
	return v.LastOilMiles + miles, on
}

// BigName is M50K for 50,000 and M100 ... M250 above.
func BigName(miles int) string {
	if miles == 50000 {
		return "M50K"
	}
	return fmt.Sprintf("M%d", miles/1000)
}

// LastSaturday is the most recent Saturday before today: weekly miles for
// the week ending then were due that morning.
func LastSaturday(today time.Time) time.Time {
	today = dateOnly(today)
	back := (int(today.Weekday()) - int(time.Saturday) + 7) % 7
	if back == 0 {
		back = 7
	}
	return today.AddDate(0, 0, -back)
}

// Due works out what a vehicle needs today (date in its location's zone).
// Miles and dates count whichever comes first, for the due point and for
// the early warning (owner, 2026-12-31). lastMiles is the date of its last
// MLEU entry (zero = never).
func (v Vehicle) Due(p FleetPlan, today, lastMiles time.Time) []DueItem {
	if !activeStatus(v.Status) {
		return nil
	}
	today = dateOnly(today)
	var out []DueItem
	status := func(overdue, soon bool) string {
		switch {
		case overdue:
			return "OVERDUE"
		case soon:
			return "DUE SOON"
		}
		return ""
	}

	// routine maintenance (RMAN)
	nm, nd := v.NextOil(p)
	over := v.Miles >= nm || (!nd.IsZero() && !today.Before(nd))
	soon := v.Miles >= nm-p.WarnMiles || (!nd.IsZero() && !today.Before(nd.AddDate(0, 0, -p.WarnDays)))
	if st := status(over, soon); st != "" {
		out = append(out, DueItem{Key: "OIL", Code: "RMAN", What: "ROUTINE MAINT (RMAN)", DueMiles: nm, DueOn: nd, Status: st})
	}

	// 50,000-mile services
	if next := v.LastBig + p.BigEvery; p.BigEvery > 0 && next <= p.BigMax {
		over := v.Miles >= next
		soon := v.Miles >= next-p.BigWarnMiles
		if st := status(over, soon); st != "" {
			name := BigName(next)
			out = append(out, DueItem{Key: name, Code: name, What: fmt.Sprintf("%s %s MI SERVICE", name, Commas(next)), DueMiles: next, Status: st})
		}
	}

	// tags
	if !v.TagsExpire.IsZero() {
		exp := dateOnly(v.TagsExpire)
		over := !today.Before(exp)
		soon := !today.Before(exp.AddDate(0, 0, -p.TagWarnDays))
		if st := status(over, soon); st != "" {
			out = append(out, DueItem{Key: "TAGS:" + exp.Format("2006-01-02"), Code: "PROS", What: "TAG RENEWAL", DueOn: exp, Status: st})
		}
	}

	// weekly miles from the driver, due Saturday morning
	if v.Status == "ASGN" || v.Status == "LOAN" {
		sat := LastSaturday(today)
		weekStart := sat.AddDate(0, 0, -6)
		newlyAssigned := !v.AssignedOn.IsZero() && dateOnly(v.AssignedOn).After(weekStart)
		if !newlyAssigned && (lastMiles.IsZero() || dateOnly(lastMiles).Before(weekStart)) {
			out = append(out, DueItem{Key: "MLEU:" + sat.Format("2006-01-02"), Code: "MLEU", What: "WEEKLY MILES (MLEU)",
				DueOn: sat, Status: "MISSING"})
		}
	}
	return out
}

// ---- database

func (s *Store) FleetPlan(ctx context.Context) (FleetPlan, error) {
	var p FleetPlan
	err := s.DB.QueryRow(ctx, `SELECT oil_miles, oil_months, warn_miles, warn_days, big_every, big_max, big_warn_miles,
		tag_warn_days FROM fleet_plan WHERE id=1`).Scan(&p.OilMiles, &p.OilMonths, &p.WarnMiles, &p.WarnDays,
		&p.BigEvery, &p.BigMax, &p.BigWarnMiles, &p.TagWarnDays)
	return p, err
}

func (s *Store) SetFleetPlan(ctx context.Context, p FleetPlan) error {
	_, err := s.DB.Exec(ctx, `UPDATE fleet_plan SET oil_miles=$1, oil_months=$2, warn_miles=$3, warn_days=$4,
		big_every=$5, big_max=$6, big_warn_miles=$7, tag_warn_days=$8 WHERE id=1`,
		p.OilMiles, p.OilMonths, p.WarnMiles, p.WarnDays, p.BigEvery, p.BigMax, p.BigWarnMiles, p.TagWarnDays)
	return err
}

const vehCols = `vehicle_id, vin, year, make, model, color, status, home_location, garage_hub, assigned_to, assigned_on,
	plate, county, tags_expire, miles, in_service_on, last_oil_miles, last_oil_on, last_big, oil_miles, oil_months`

func scanVehicle(row pgx.Row) (Vehicle, error) {
	var v Vehicle
	var asg, tags, isv, oil *time.Time
	var om, omo *int
	err := row.Scan(&v.ID, &v.VIN, &v.Year, &v.Make, &v.Model, &v.Color, &v.Status, &v.HomeLocation, &v.GarageHub,
		&v.AssignedTo, &asg, &v.Plate, &v.County, &tags, &v.Miles, &isv, &v.LastOilMiles, &oil, &v.LastBig, &om, &omo)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrNotFound
	}
	for _, p := range []struct {
		src *time.Time
		dst *time.Time
	}{{asg, &v.AssignedOn}, {tags, &v.TagsExpire}, {isv, &v.InServiceOn}, {oil, &v.LastOilOn}} {
		if p.src != nil {
			*p.dst = *p.src
		}
	}
	if om != nil {
		v.OilMiles = *om
	}
	if omo != nil {
		v.OilMonths = *omo
	}
	return v, err
}

func nullDate(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return dateOnly(t)
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func (s *Store) Vehicle(ctx context.Context, id string) (Vehicle, error) {
	return scanVehicle(s.DB.QueryRow(ctx, `SELECT `+vehCols+` FROM vehicles WHERE vehicle_id=$1`, strings.ToUpper(id)))
}

// Vehicles lists the fleet a location sees: the home office sees all; a
// branch its own vehicles; a hub its own and the ones its garage services.
func (s *Store) Vehicles(ctx context.Context, loc Location) ([]Vehicle, error) {
	q := `SELECT ` + vehCols + ` FROM vehicles`
	var args []any
	if loc.Kind != "HOMEOFFICE" {
		q += ` WHERE home_location=$1 OR garage_hub=$1`
		args = append(args, loc.Code)
	}
	rows, err := s.DB.Query(ctx, q+` ORDER BY vehicle_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Vehicle
	for rows.Next() {
		v, err := scanVehicle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// VehiclesAssignedTo lists vehicles a driver has (for weekly miles).
func (s *Store) VehiclesAssignedTo(ctx context.Context, username string) ([]Vehicle, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+vehCols+` FROM vehicles WHERE assigned_to=$1 AND status IN ('ASGN','LOAN')
		ORDER BY vehicle_id`, strings.ToUpper(username))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Vehicle
	for rows.Next() {
		v, err := scanVehicle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func insertLog(ctx context.Context, tx pgx.Tx, e *LogEntry) error {
	var miles any
	if e.Miles >= 0 {
		miles = e.Miles
	}
	err := tx.QueryRow(ctx, `INSERT INTO vehicle_log (vehicle_id, entry_on, code, description, miles, username, operator_no,
		done_by, vendor, cost_cents, due_key) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		e.VehicleID, dateOnly(e.On), e.Code, e.Description, miles, e.User, e.Operator, e.DoneBy, e.Vendor, e.CostCents,
		e.Key).Scan(&e.ID)
	if err != nil {
		return err
	}
	for i, c := range e.Checks {
		if _, err := tx.Exec(ctx, `INSERT INTO vehicle_checks (log_id, line_no, item, result) VALUES ($1,$2,$3,$4)`,
			e.ID, i+1, c.Item, c.Result); err != nil {
			return err
		}
	}
	return nil
}

// closeKeys closes open AREQs whose due key starts with any prefix (an RMAN
// closes OIL, an M100 closes M100, a tag renewal closes TAGS:...).
func closeKeys(ctx context.Context, tx pgx.Tx, vehicle string, by int64, prefixes []string) error {
	for _, p := range prefixes {
		if _, err := tx.Exec(ctx, `UPDATE vehicle_log SET closed_by=$1 WHERE vehicle_id=$2 AND code='AREQ'
			AND closed_by IS NULL AND due_key LIKE $3`, by, vehicle, p+"%"); err != nil {
			return err
		}
	}
	return nil
}

// CreateVehicle saves a new vehicle with its VIDA/UNPR/PROS/INTM entries.
func (s *Store) CreateVehicle(ctx context.Context, v *Vehicle, entries []LogEntry) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO vehicles (vehicle_id, vin, year, make, model, color, status, home_location,
		garage_hub, plate, county, tags_expire, miles, last_oil_miles) VALUES ($1,$2,$3,$4,$5,$6,'UNPR',$7,$8,$9,$10,$11,$12,$12)`,
		v.ID, v.VIN, v.Year, v.Make, v.Model, v.Color, v.HomeLocation, v.GarageHub, v.Plate, v.County,
		nullDate(v.TagsExpire), v.Miles)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return ErrExists
		}
		return err
	}
	for i := range entries {
		entries[i].VehicleID = v.ID
		if err := insertLog(ctx, tx, &entries[i]); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ErrExists: the key is already used.
var ErrExists = errors.New("already exists")

// SaveVehicle updates a vehicle and appends its log entries in one
// transaction. close lists AREQ key prefixes the last entry closes.
func (s *Store) SaveVehicle(ctx context.Context, v Vehicle, entries []LogEntry, close []string) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `UPDATE vehicles SET vin=$2, year=$3, make=$4, model=$5, color=$6, status=$7, home_location=$8,
		garage_hub=$9, assigned_to=$10, assigned_on=$11, plate=$12, county=$13, tags_expire=$14, miles=$15,
		in_service_on=$16, last_oil_miles=$17, last_oil_on=$18, last_big=$19, oil_miles=$20, oil_months=$21,
		updated_at=now() WHERE vehicle_id=$1`,
		v.ID, v.VIN, v.Year, v.Make, v.Model, v.Color, v.Status, v.HomeLocation, v.GarageHub, v.AssignedTo,
		nullDate(v.AssignedOn), v.Plate, v.County, nullDate(v.TagsExpire), v.Miles, nullDate(v.InServiceOn),
		v.LastOilMiles, nullDate(v.LastOilOn), v.LastBig, nullInt(v.OilMiles), nullInt(v.OilMonths))
	if err != nil {
		return err
	}
	var last int64
	for i := range entries {
		entries[i].VehicleID = v.ID
		if err := insertLog(ctx, tx, &entries[i]); err != nil {
			return err
		}
		last = entries[i].ID
	}
	if last != 0 && len(close) > 0 {
		if err := closeKeys(ctx, tx, v.ID, last, close); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// VehicleLog returns the whole service log, oldest first.
func (s *Store) VehicleLog(ctx context.Context, id string) ([]LogEntry, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, vehicle_id, entry_on, code, description, miles, username, operator_no, done_by,
		vendor, cost_cents, due_key, closed_by FROM vehicle_log WHERE vehicle_id=$1 ORDER BY id`, strings.ToUpper(id))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogEntry
	idx := map[int64]int{}
	for rows.Next() {
		var e LogEntry
		var miles *int
		var closed *int64
		if err := rows.Scan(&e.ID, &e.VehicleID, &e.On, &e.Code, &e.Description, &miles, &e.User, &e.Operator,
			&e.DoneBy, &e.Vendor, &e.CostCents, &e.Key, &closed); err != nil {
			return nil, err
		}
		e.Miles = -1
		if miles != nil {
			e.Miles = *miles
		}
		if closed != nil {
			e.ClosedBy = *closed
		}
		idx[e.ID] = len(out)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	crow, err := s.DB.Query(ctx, `SELECT c.log_id, c.item, c.result FROM vehicle_checks c JOIN vehicle_log l ON l.id=c.log_id
		WHERE l.vehicle_id=$1 ORDER BY c.log_id, c.line_no`, strings.ToUpper(id))
	if err != nil {
		return nil, err
	}
	defer crow.Close()
	for crow.Next() {
		var id int64
		var c Check
		if err := crow.Scan(&id, &c.Item, &c.Result); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			out[i].Checks = append(out[i].Checks, c)
		}
	}
	return out, crow.Err()
}

// LastMileage is the date of the vehicle's latest MLEU entry.
func (s *Store) LastMileage(ctx context.Context, id string) (time.Time, error) {
	var t *time.Time
	err := s.DB.QueryRow(ctx, `SELECT max(entry_on) FROM vehicle_log WHERE vehicle_id=$1 AND code='MLEU'`, id).Scan(&t)
	if err != nil || t == nil {
		return time.Time{}, err
	}
	return *t, nil
}

// OpenRequests lists the due keys with an open AREQ, or an AMSG for MLEU.
func (s *Store) openKeys(ctx context.Context, id string) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, `SELECT due_key FROM vehicle_log WHERE vehicle_id=$1 AND due_key<>''
		AND ((code='AREQ' AND closed_by IS NULL) OR (code='AMSG' AND due_key LIKE 'MLEU:%'))`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// FleetCheck is the nightly maintenance check: for every vehicle it works
// out what is due (in the vehicle's home location's time zone) and writes
// one AREQ plus one AMSG for each new item; missing weekly miles get an
// AMSG for the driver and their manager. Running it twice writes nothing
// new. Returns the number of entries written.
func (s *Store) FleetCheck(ctx context.Context, now time.Time) (int, error) {
	plan, err := s.FleetPlan(ctx)
	if err != nil {
		return 0, err
	}
	all, err := s.Vehicles(ctx, Location{Kind: "HOMEOFFICE"})
	if err != nil {
		return 0, err
	}
	zones := map[string]*time.Location{}
	written := 0
	for _, v := range all {
		z, ok := zones[v.HomeLocation]
		if !ok {
			loc, err := s.Location(ctx, v.HomeLocation)
			if err != nil {
				return written, err
			}
			z = loc.Zone()
			zones[v.HomeLocation] = z
		}
		today := dateOnly(now.In(z))
		last, err := s.LastMileage(ctx, v.ID)
		if err != nil {
			return written, err
		}
		due := v.Due(plan, today, last)
		if len(due) == 0 {
			continue
		}
		open, err := s.openKeys(ctx, v.ID)
		if err != nil {
			return written, err
		}
		var entries []LogEntry
		for _, d := range due {
			if open[d.Key] {
				continue
			}
			sys := func(code, desc string) LogEntry {
				return LogEntry{VehicleID: v.ID, On: today, Code: code, Description: desc, Miles: v.Miles, User: "SYSTEM", Key: d.Key}
			}
			switch d.Code {
			case "MLEU":
				entries = append(entries, sys("AMSG", fmt.Sprintf("WEEKLY MILES MISSING FOR WEEK ENDING %s. DRIVER %s AND MANAGER NOTIFIED.",
					d.DueOn.Format("01/02/2006"), or(v.AssignedTo, "-"))))
			case "RMAN":
				entries = append(entries, sys("AREQ", fmt.Sprintf("ROUTINE MAINTENANCE DUE AT %s MI OR %s", Commas(d.DueMiles),
					d.DueOn.Format("01/02/2006"))), sys("AMSG", "VEHICLE IS REQUIRING OIL CHANGE!"))
			case "PROS":
				entries = append(entries, sys("AREQ", "TAG RENEWAL DUE BY "+d.DueOn.Format("01/02/2006")),
					sys("AMSG", "VEHICLE TAGS EXPIRE "+d.DueOn.Format("01/02/2006")+"!"))
			default:
				entries = append(entries, sys("AREQ", fmt.Sprintf("%s DUE AT %s MI", FleetCodes[d.Code], Commas(d.DueMiles))),
					sys("AMSG", "VEHICLE IS REQUIRING ITS "+FleetCodes[d.Code]+"!"))
			}
		}
		if len(entries) == 0 {
			continue
		}
		if err := s.appendLog(ctx, entries); err != nil {
			return written, err
		}
		written += len(entries)
	}
	return written, nil
}

func (s *Store) appendLog(ctx context.Context, entries []LogEntry) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for i := range entries {
		if entries[i].VehicleID == "" {
			return errors.New("log entry without vehicle")
		}
		if err := insertLog(ctx, tx, &entries[i]); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// AppendLog adds entries that change nothing on the vehicle (SREQ, INFO).
func (s *Store) AppendLog(ctx context.Context, entries []LogEntry) error {
	return s.appendLog(ctx, entries)
}

// Commas formats 24880 as 24,880.
func Commas(n int) string {
	s := fmt.Sprint(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// Locations lists every location (codes in order).
func (s *Store) Locations(ctx context.Context) ([]Location, error) {
	rows, err := s.DB.Query(ctx, `SELECT code, kind, name, address1, city, state, zip, phone, manager, tax_rate_bp, is_test,
		time_zone FROM locations ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Location
	for rows.Next() {
		var l Location
		if err := rows.Scan(&l.Code, &l.Kind, &l.Name, &l.Address1, &l.City, &l.State, &l.Zip, &l.Phone, &l.Manager,
			&l.TaxRateBP, &l.IsTest, &l.TimeZone); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
