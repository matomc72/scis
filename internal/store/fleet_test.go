package store

import (
	"testing"
	"time"
)

var plan = FleetPlan{OilMiles: 5000, OilMonths: 6, WarnMiles: 500, WarnDays: 14, BigEvery: 50000, BigMax: 250000,
	BigWarnMiles: 1000, TagWarnDays: 30}

func d(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

func keys(items []DueItem) map[string]string {
	m := map[string]string{}
	for _, i := range items {
		m[i.Key] = i.Status
	}
	return m
}

func TestDueWhicheverComesFirst(t *testing.T) {
	v := Vehicle{ID: "T2680", Status: "PRKD", Miles: 24000, LastOilMiles: 20012, LastOilOn: d("2026-08-02"),
		TagsExpire: d("2027-08-11"), LastBig: 0}
	// nothing due yet: 988 miles and a month away
	if got := keys(v.Due(plan, d("2026-12-31"), time.Time{})); len(got) != 0 {
		t.Fatalf("nothing should be due, got %v", got)
	}
	// miles warning first (within 500 miles)
	v.Miles = 24600
	if got := keys(v.Due(plan, d("2026-12-31"), time.Time{})); got["OIL"] != "DUE SOON" {
		t.Errorf("miles warning: %v", got)
	}
	// date warning first (14 days before 02/02/2027) with low miles
	v.Miles = 21000
	if got := keys(v.Due(plan, d("2027-01-19"), time.Time{})); got["OIL"] != "DUE SOON" {
		t.Errorf("date warning: %v", got)
	}
	if got := keys(v.Due(plan, d("2027-01-18"), time.Time{})); got["OIL"] != "" {
		t.Errorf("15 days out should not warn: %v", got)
	}
	// overdue by date even with low miles
	if got := keys(v.Due(plan, d("2027-02-02"), time.Time{})); got["OIL"] != "OVERDUE" {
		t.Errorf("date overdue: %v", got)
	}
	// overdue by miles before the date
	v.Miles = 25100
	if got := keys(v.Due(plan, d("2026-12-31"), time.Time{})); got["OIL"] != "OVERDUE" {
		t.Errorf("miles overdue: %v", got)
	}
	// per-vehicle plan
	v.OilMiles, v.Miles = 7500, 25100
	if got := keys(v.Due(plan, d("2026-12-31"), time.Time{})); got["OIL"] != "" {
		t.Errorf("7,500-mile vehicle plan should not be due: %v", got)
	}
}

func TestDueBigServicesTagsAndMiles(t *testing.T) {
	v := Vehicle{ID: "T2681", Status: "ASGN", Miles: 49100, LastOilMiles: 48000, LastOilOn: d("2026-12-01"),
		TagsExpire: d("2027-01-20"), AssignedOn: d("2026-01-01")}
	got := keys(v.Due(plan, d("2026-12-31"), d("2026-12-26")))
	if got["M50K"] != "DUE SOON" || got["TAGS:2027-01-20"] != "DUE SOON" || got["MLEU:2026-12-26"] != "" {
		t.Errorf("got %v", got)
	}
	v.Miles, v.LastBig = 100200, 50000
	got = keys(v.Due(plan, d("2026-12-31"), d("2026-12-19")))
	if got["M100"] != "OVERDUE" || got["MLEU:2026-12-26"] != "MISSING" {
		t.Errorf("got %v", got)
	}
	v.LastBig = 250000
	if got := keys(v.Due(plan, d("2026-12-31"), d("2026-12-26"))); got["M300"] != "" {
		t.Errorf("nothing after M250: %v", got)
	}
	v.Status = "OSRV"
	if got := v.Due(plan, d("2026-12-31"), time.Time{}); got != nil {
		t.Errorf("out-of-service vehicles are not checked: %v", got)
	}
}

func TestLastSaturday(t *testing.T) {
	for in, want := range map[string]string{"2026-12-31": "2026-12-26", "2027-01-02": "2026-12-26", "2027-01-03": "2027-01-02"} {
		if got := LastSaturday(d(in)).Format("2006-01-02"); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if Commas(250000) != "250,000" || Commas(5) != "5" {
		t.Error("commas")
	}
}
