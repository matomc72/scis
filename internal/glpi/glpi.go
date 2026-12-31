// Package glpi reads GLPI tickets for work orders. The first slice ships a
// stub; the real client (GLPI REST API with an app token and a least-
// privilege svc- user token) comes when SCIS-DEVT01 can reach GLPI.
package glpi

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Task struct {
	ID      int
	Tech    string
	Date    time.Time
	Minutes int // exact duration as logged; never rounded
	Content string
	Private bool // private tasks WITH time still print (spec: full transparency)
}

type Ticket struct {
	ID     int64
	Title  string
	Status string // NEW, ASSIGNED, PLANNED, PENDING, SOLVED, CLOSED
	Tasks  []Task
}

func (t Ticket) Solved() bool { return t.Status == "SOLVED" || t.Status == "CLOSED" }

// TimedTasks returns tasks that carry time (these all print on the work log).
func (t Ticket) TimedTasks() []Task {
	var out []Task
	for _, k := range t.Tasks {
		if k.Minutes > 0 {
			out = append(out, k)
		}
	}
	return out
}

// TotalMinutes sums every timed task, to the minute.
func (t Ticket) TotalMinutes() int {
	n := 0
	for _, k := range t.Tasks {
		n += k.Minutes
	}
	return n
}

// LaborCents prices exact minutes at an hourly rate. Time is never rounded;
// only the money is rounded to the nearest cent at the end.
func LaborCents(minutes int, rateCents int64) int64 {
	n := int64(minutes) * rateCents
	return (n + 30) / 60
}

// Duration formats minutes as "1 HR 47 MIN".
func Duration(minutes int) string {
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d MIN", m)
	case m == 0:
		return fmt.Sprintf("%d HR", h)
	default:
		return fmt.Sprintf("%d HR %d MIN", h, m)
	}
}

type Client interface {
	Ticket(ctx context.Context, id int64) (Ticket, error)
	CreateTicket(ctx context.Context, title, content string) (int64, error)
	Name() string
}

// Stub is an in-memory GLPI for development. Tickets it hasn't seen are made
// up from the ticket number so every number "exists": numbers ending in 0-6
// come back SOLVED with two timed tasks and one private note; 7-9 come back
// still being worked (ASSIGNED).
type Stub struct {
	mu      sync.Mutex
	tickets map[int64]Ticket
	next    int64
}

func NewStub() *Stub { return &Stub{tickets: map[int64]Ticket{}, next: 900001} }

func (s *Stub) Name() string { return "GLPI STUB" }

func (s *Stub) Put(t Ticket) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tickets[t.ID] = t
}

func (s *Stub) Ticket(ctx context.Context, id int64) (Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.tickets[id]; ok {
		return t, nil
	}
	if id <= 0 {
		return Ticket{}, fmt.Errorf("ticket %d not found", id)
	}
	base := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC) // 9:00 AM Eastern
	t := Ticket{ID: id, Title: fmt.Sprintf("STUB TICKET %d", id), Status: "SOLVED"}
	if id%10 >= 7 {
		t.Status = "ASSIGNED"
	}
	m1 := 30 + int(id%47) // 30-76 minutes
	m2 := 15 + int(id%31) // 15-45 minutes
	t.Tasks = []Task{
		{ID: 1, Tech: "TECH01", Date: base, Minutes: m1, Content: "DIAGNOSED DEVICE, RAN HARDWARE TESTS"},
		{ID: 2, Tech: "TECH01", Date: base.Add(26 * time.Hour), Minutes: m2, Content: "COMPLETED REPAIR AND VERIFIED"},
		{ID: 3, Tech: "TECH02", Date: base.Add(27 * time.Hour), Minutes: 0, Content: "INTERNAL NOTE: CUSTOMER PREFERS TEXT", Private: true},
	}
	s.tickets[id] = t
	return t, nil
}

func (s *Stub) CreateTicket(ctx context.Context, title, content string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.next
	s.next++
	s.tickets[id] = Ticket{ID: id, Title: strings.ToUpper(title), Status: "NEW"}
	return id, nil
}
