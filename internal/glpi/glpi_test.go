package glpi

import (
	"context"
	"testing"
)

func TestLaborIsExactMinutes(t *testing.T) {
	// 81 minutes at $60.00/hr = $81.00; 47 minutes at $80.00/hr = $62.666.. -> $62.67
	if got := LaborCents(81, 6000); got != 8100 {
		t.Errorf("81 min = %d", got)
	}
	if got := LaborCents(47, 8000); got != 6267 {
		t.Errorf("47 min = %d", got)
	}
	if Duration(81) != "1 HR 21 MIN" || Duration(45) != "45 MIN" || Duration(120) != "2 HR" {
		t.Error("duration format")
	}
}

func TestStub(t *testing.T) {
	s := NewStub()
	tk, _ := s.Ticket(context.Background(), 12344)
	if !tk.Solved() || tk.TotalMinutes() != 81 || len(tk.TimedTasks()) != 2 {
		t.Errorf("stub 12344: %+v", tk)
	}
	tk, _ = s.Ticket(context.Background(), 12347)
	if tk.Solved() {
		t.Error("numbers ending 7-9 are still being worked")
	}
}
