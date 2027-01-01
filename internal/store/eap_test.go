package store

import (
	"testing"
	"time"
)

var plan2018 = EAPPlan{
	FTGradePct: []int{100, 75, 50, 25, 0}, PTGradePct: []int{75, 50, 25, 10, 0},
	FTGPABonus: []int64{100000, 75000, 50000, 25000}, PTGPABonus: []int64{75000, 50000, 25000, 10000},
	FTBooksPct: 50, PTBooksPct: 25, TaxFreeCap: 525000,
}

func TestComputeEAPFullTime(t *testing.T) {
	c := EAPClaim{Program: "EAP", Relation: "SELF", Enrollment: "FULL-TIME", BooksCents: 31999, Classes: []EAPClass{
		{Name: "EFF PUBLIC SPEAKING", Credits: 3, PriceCents: 10000, Grade: "A"}, // 300.00 x 100%
		{Name: "COLLEGE ALGEBRA", Credits: 4, PriceCents: 10000, Grade: "B"},     // 400.00 x 75%
		{Name: "INTRO TO NETWORKING", Credits: 3, PriceCents: 10000, Grade: "C"}, // 300.00 x 50%
	}}
	ComputeEAP(plan2018, &c)
	// GPA (12+12+6)/10 = 3.00 -> $750; books 319.99 x 50% = 160.00 (half cent up)
	if c.TuitionCents != 100000 || c.TuitionAward != 30000+30000+15000 || c.GPA != 300 ||
		c.GPABonus != 75000 || c.BooksAward != 16000 || c.TotalCents != 75000+75000+16000 {
		t.Fatalf("got %+v", c)
	}
}

func TestComputeEAPPartTimeAndTruncatedGPA(t *testing.T) {
	// 3 A + 3 A + 1 B = (12+12+3)/7 = 3.857 -> 3.85, never rounded up
	c := EAPClaim{Program: "EAP", Enrollment: "PART-TIME", Classes: []EAPClass{
		{Credits: 3, PriceCents: 20000, Grade: "A"}, {Credits: 3, PriceCents: 20000, Grade: "A"},
		{Credits: 1, PriceCents: 20000, Grade: "B"},
	}}
	ComputeEAP(plan2018, &c)
	if c.GPA != 385 || c.GPABonus != 50000 || c.TuitionAward != 45000+45000+10000 {
		t.Fatalf("got GPA %d bonus %d award %d", c.GPA, c.GPABonus, c.TuitionAward)
	}
	// all F: nothing back, no bonus
	c = EAPClaim{Enrollment: "FULL-TIME", Classes: []EAPClass{{Credits: 3, PriceCents: 10000, Grade: "F"}}}
	ComputeEAP(plan2018, &c)
	if c.TotalCents != 0 || c.GPA != 0 {
		t.Fatalf("all F: %+v", c)
	}
	if GPABand(399) != 1 || GPABand(400) != 0 || GPABand(99) != -1 {
		t.Fatal("GPA bands")
	}
}

func TestTaxable(t *testing.T) {
	self := EAPClaim{Program: "EAP", Relation: "SELF", TuitionAward: 300000, BooksAward: 20000, GPABonus: 100000,
		TotalCents: 420000}
	if got := Taxable(self, 525000, 0); got != 100000 {
		t.Errorf("under the cap only the bonus is taxable, got %d", got)
	}
	if got := Taxable(self, 525000, 400000); got != 420000-125000 {
		t.Errorf("past the cap, got %d", got)
	}
	child := self
	child.Relation = "CHILD"
	if Taxable(child, 525000, 0) != 420000 {
		t.Error("a child's award is taxable")
	}
	if Taxable(EAPClaim{Program: "PDAP", TotalCents: 39200}, 525000, 0) != 0 {
		t.Error("PDAP exam fee is tax-free (placeholder)")
	}
}

func TestSchoolYear(t *testing.T) {
	if SchoolYear(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) != "2026-2027" ||
		SchoolYear(time.Date(2027, 8, 20, 0, 0, 0, 0, time.UTC)) != "2027-2028" {
		t.Fatal("school year")
	}
}
