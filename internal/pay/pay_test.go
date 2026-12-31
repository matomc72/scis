package pay

import "testing"

func TestSimulator(t *testing.T) {
	if _, err := (Simulator{Env: "PROD"}).Charge(1000, "APPROVE"); err != ErrRefusedInProd {
		t.Fatal("PROD must refuse the simulator")
	}
	s := Simulator{Env: "DEVT", Auto: true}
	cases := map[int64]Status{1000: Approved, 1001: Declined, 1002: Timeout}
	for amt, want := range cases {
		r, err := s.Charge(amt, "")
		if err != nil || r.Status != want || !r.Simulated {
			t.Errorf("auto %d: %+v %v, want %s", amt, r, err, want)
		}
	}
	r, _ := Simulator{Env: "DEVT"}.Charge(1001, "PARTIAL")
	if r.Status != Partial || r.ApprovedCents != 500 {
		t.Errorf("partial: %+v", r)
	}
}
