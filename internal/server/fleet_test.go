package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matomc72/scis/internal/store"
)

// TestFleet: add a vehicle, put it in service with a driver, log routine
// maintenance with its checklist (done in house), run the nightly check,
// see SERVICE DUE, print the log, renew the tags (closes the AREQ), and let
// the driver (ADD MILES FOR WEEK only) enter weekly miles.
func TestFleet(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	tm, spool := startSession(t, st, "DEVT")
	if err := st.AddUser(ctx, store.User{Username: "DRIVER", First: "TEST", Last: "DRIVER", JobCode: "30-04-01",
		HomeLocation: "B999", Domains: []string{"BRANCH"}, Subsystems: []string{}, Endorsements: []string{}}, pw); err != nil {
		t.Fatal(err)
	}
	drv, _ := st.User(ctx, "DRIVER")

	tm.expect("LOGON USERNAME")
	tm.send("mgr"+cr, pw+cr, cr)
	tm.expect("MAIN MENU")
	tm.expect("4  TRANSPORTATION DEPARTMENT")
	tm.send("4" + cr)
	tm.expect("TRANSPORTATION MENU")
	tm.expect("1  ADD VEHICLE TO FLEET")
	tm.shot("20-transportation-menu")

	// ---- add vehicle
	tm.send("1" + cr)
	tm.expect("ADD VEHICLE TO FLEET")
	tm.send("2680" + cr) // not a letter + digits
	tm.expect("T10E")
	tm.send("t2680"+cr, "1ftbw2cm5nka01234"+cr, "2022"+cr, "ford"+cr, "transit"+cr, "white"+cr, cr, cr,
		"oh xxx xx55"+cr, "lake"+cr, "01/20/27"+cr, "20012"+cr)
	tm.expect("CHANGE WHICH LINE?")
	tm.shot("21-add-vehicle")
	tm.send(cr)
	tm.expect("EDIT VEHICLE T2680")
	tm.expect("ADDED AS UNPR")

	// ---- put it in service, assigned to the driver
	tm.send("7"+cr, "A", cr)
	tm.expect("ASSIGNED TO")
	tm.send("8"+cr, "driver"+cr, cr)
	tm.expect("INFORMATION SAVED")
	v, err := st.Vehicle(ctx, "T2680")
	if err != nil || v.Status != "ASGN" || v.AssignedTo != "DRIVER" || v.GarageHub != "H9898" || v.InServiceOn.IsZero() {
		t.Fatalf("vehicle after assign: %+v %v", v, err)
	}

	// ---- routine maintenance, in house, with the checklist
	tm.send(f7)
	tm.expect("ADD SERVICE ENTRY T2680")
	tm.send(cr, cr, "20500"+cr, cr, "64.99"+cr)
	tm.expect("CHANGE WHICH LINE?")
	tm.expect("IN HOUSE AT H9898")
	tm.shot("22-add-service-entry")
	tm.send(cr)
	tm.expect("ROUTINE MAINTENANCE T2680")
	tm.send("C", cr) // oil and filter: changed
	for i := 1; i < len(store.RoutineChecklist)-1; i++ {
		tm.send("D", cr)
	}
	tm.send("N", cr) // last item: not done
	tm.expect("CHANGE WHICH LINE?")
	tm.shot("23-routine-checklist")
	tm.send(cr)
	tm.expect("RMAN SAVED ON T2680")
	tm.shot("24-edit-vehicle")
	var checks, cost int64
	var doneBy string
	st.DB.QueryRow(ctx, `SELECT count(*) FROM vehicle_checks`).Scan(&checks)
	st.DB.QueryRow(ctx, `SELECT done_by, cost_cents FROM vehicle_log WHERE code='RMAN'`).Scan(&doneBy, &cost)
	if checks != int64(len(store.RoutineChecklist)) || doneBy != "HUB" || cost != 6499 {
		t.Errorf("RMAN: %d checks, done by %q, cost %d", checks, doneBy, cost)
	}

	// ---- nightly check: oil within 500 miles, tags within 30 days
	st.DB.Exec(ctx, `UPDATE vehicles SET miles=25100, tags_expire=current_date + 10 WHERE vehicle_id='T2680'`)
	n, err := st.FleetCheck(ctx, time.Now())
	if err != nil || n != 4 {
		t.Fatalf("fleet check wrote %d entries (%v), want 4 (2 AREQ + 2 AMSG)", n, err)
	}
	if n, _ := st.FleetCheck(ctx, time.Now()); n != 0 {
		t.Fatalf("second fleet check wrote %d, want 0", n)
	}

	// ---- service due
	tm.send(f3)
	tm.expect("TRANSPORTATION MENU")
	tm.expect("SERVICE DUE: 2 ITEM(S)")
	tm.send("4" + cr)
	tm.expect("ROUTINE MAINT (RMAN)")
	tm.expect("TAG RENEWAL")
	tm.expect("DUE SOON")
	tm.shot("25-service-due")
	tm.send(f3)

	// ---- service log + print
	tm.send("5"+cr, "t2680"+cr)
	tm.expect("SERVICE LOG T2680")
	tm.expect("AREQ")
	tm.expect("END OF SERVICE LOG")
	tm.shot("26-service-log")
	tm.send(f6)
	tm.expect("SERVICE LOG PRINTED")
	if fi, err := os.Stat(filepath.Join(spool, "LOG-T2680.pdf")); err != nil || fi.Size() < 1000 {
		t.Fatalf("service log not spooled: %v", err)
	}
	if dir := os.Getenv("SCIS_SHOTS"); dir != "" {
		b, _ := os.ReadFile(filepath.Join(spool, "LOG-T2680.pdf"))
		os.WriteFile(filepath.Join(dir, "LOG-T2680.pdf"), b, 0o644)
	}
	tm.send(f3)
	tm.expect("TRANSPORTATION MENU")

	// ---- renew the tags: closes the tag AREQ
	tm.send("3"+cr, "t2680"+cr)
	tm.expect("EDIT VEHICLE T2680")
	tm.send("13"+cr, "01/20/28"+cr, cr)
	tm.expect("INFORMATION SAVED")
	var open int
	st.DB.QueryRow(ctx, `SELECT count(*) FROM vehicle_log WHERE code='AREQ' AND closed_by IS NULL AND due_key LIKE 'TAGS:%'`).Scan(&open)
	if open != 0 {
		t.Errorf("tag AREQ still open after renewal")
	}
	tm.send(f3)
	tm.expect("TRANSPORTATION MENU")
	tm.send(f3)
	tm.expect("MAIN MENU")
	tm.send(f3, "Y"+cr)

	// ---- the driver only gets ADD MILES FOR WEEK
	tm.expect("LOGON USERNAME")
	tm.send("driver"+cr, pw+cr, cr)
	tm.expect("MAIN MENU")
	tm.expect("TRANSPORTATION DEPARTMENT")
	if strings.Contains(tm.scr.Dump(), "SALES") {
		t.Fatal("driver should not see SALES")
	}
	tm.send("2" + cr)
	tm.expect("1  ADD MILES FOR WEEK")
	if strings.Contains(tm.scr.Dump(), "ADD VEHICLE") {
		t.Fatal("driver should only have ADD MILES FOR WEEK")
	}
	tm.send("1" + cr)
	tm.expect("ADD MILES FOR WEEK")
	tm.expect("T2680")
	tm.send("25000" + cr) // lower than 25,100
	tm.expect("CHANGE WHICH LINE?")
	tm.send(cr)
	tm.expect("T02E")
	tm.send("4"+cr, "25300"+cr, cr)
	tm.expect("MILES SAVED FOR T2680")
	var miles, op int
	st.DB.QueryRow(ctx, `SELECT miles FROM vehicles WHERE vehicle_id='T2680'`).Scan(&miles)
	st.DB.QueryRow(ctx, `SELECT operator_no FROM vehicle_log WHERE code='MLEU'`).Scan(&op)
	if miles != 25300 || op != drv.OperatorNo {
		t.Errorf("miles %d (want 25300), MLEU operator %d (want %d)", miles, op, drv.OperatorNo)
	}
}
