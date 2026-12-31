package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Work order statuses (spec "Work orders").
var WOStatuses = []struct{ Code, Text string }{
	{"CI", "CHECKED IN"},
	{"DG", "DIAGNOSING"},
	{"WA", "WAITING FOR APPROVAL"},
	{"WP", "WAITING FOR PARTS"},
	{"IR", "IN REPAIR"},
	{"QC", "QUALITY CHECK"},
	{"RP", "READY FOR PICKUP"},
	{"PU", "PICKED UP"},
	{"CX", "CANCELLED"},
}

func WOStatusText(code string) string {
	for _, s := range WOStatuses {
		if s.Code == code {
			return s.Text
		}
	}
	return code
}

// woNext lists the moves allowed from each status. PU (picked up) only
// happens through checkout, so it is not offered here.
var woNext = map[string][]string{
	"CI": {"DG", "CX"},
	"DG": {"WA", "WP", "IR", "CX"},
	"WA": {"IR", "WP", "CX"},
	"WP": {"IR", "WA", "CX"},
	"IR": {"QC", "WA", "WP"},
	"QC": {"RP", "IR"},
	"RP": {"IR"},
}

func WONextStatuses(from string) []string { return woNext[from] }

// Gates: a move that needs a signed acknowledgment first (spec "Signatures
// and initials"). The first slice records paper signatures only.
var woGates = map[[2]string]string{
	{"CI", "DG"}: "SA", // Service Authorization
	{"WA", "IR"}: "EC", // Estimate Change
}

func WOGate(from, to string) string { return woGates[[2]string{from, to}] }

type WorkOrder struct {
	No, Account, Location   string
	GLPITicket              int64
	Device, Serial, Problem string
	LaborItem               int
	EstimateCents           int64
	Status, CreatedBy       string
	CreatedAt, UpdatedAt    time.Time
}

type WOLogEntry struct {
	From, To, Note, User, Terminal string
	At                             time.Time
}

func newWONumber() string { return "WO-" + randDigits(9) }

func (s *Store) CreateWorkOrder(ctx context.Context, w *WorkOrder, terminal string) error {
	if w.GLPITicket <= 0 {
		return errors.New("a GLPI ticket number is required")
	}
	for tries := 0; tries < 10; tries++ {
		w.No = newWONumber()
		w.Status = "CI"
		tx, err := s.DB.Begin(ctx)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO work_orders (wo_no, account, location, glpi_ticket, device, serial, problem,
			labor_item, estimate_cents, status, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'CI',$10)
			RETURNING created_at, updated_at`,
			w.No, w.Account, w.Location, w.GLPITicket, w.Device, w.Serial, w.Problem, w.LaborItem, w.EstimateCents,
			w.CreatedBy).Scan(&w.CreatedAt, &w.UpdatedAt)
		if isUnique(err) {
			tx.Rollback(ctx)
			continue
		}
		if err != nil {
			tx.Rollback(ctx)
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO work_order_log (wo_no, from_status, to_status, note, username, terminal)
			VALUES ($1,'','CI','CHECKED IN',$2,$3)`, w.No, w.CreatedBy, terminal); err != nil {
			tx.Rollback(ctx)
			return err
		}
		return tx.Commit(ctx)
	}
	return errors.New("could not assign a unique work order number")
}

const woCols = `wo_no, account, location, glpi_ticket, device, serial, problem, labor_item, estimate_cents, status,
	created_by, created_at, updated_at`

func scanWO(row pgx.Row) (WorkOrder, error) {
	var w WorkOrder
	err := row.Scan(&w.No, &w.Account, &w.Location, &w.GLPITicket, &w.Device, &w.Serial, &w.Problem, &w.LaborItem,
		&w.EstimateCents, &w.Status, &w.CreatedBy, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

func (s *Store) WorkOrder(ctx context.Context, no string) (WorkOrder, error) {
	return scanWO(s.DB.QueryRow(ctx, `SELECT `+woCols+` FROM work_orders WHERE wo_no=$1`, no))
}

func (s *Store) WorkOrdersFor(ctx context.Context, account string) ([]WorkOrder, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+woCols+` FROM work_orders WHERE account=$1 ORDER BY created_at DESC LIMIT 50`, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkOrder
	for rows.Next() {
		w, err := scanWO(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// OpenWorkOrders lists work orders at a location that aren't picked up or cancelled.
func (s *Store) OpenWorkOrders(ctx context.Context, location string) ([]WorkOrder, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+woCols+` FROM work_orders WHERE location=$1 AND status NOT IN ('PU','CX')
		ORDER BY created_at LIMIT 100`, location)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkOrder
	for rows.Next() {
		w, err := scanWO(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// UpdateWorkOrderDetails changes the editable fields (not the status).
func (s *Store) UpdateWorkOrderDetails(ctx context.Context, w WorkOrder) error {
	_, err := s.DB.Exec(ctx, `UPDATE work_orders SET device=$2, serial=$3, problem=$4, labor_item=$5, estimate_cents=$6,
		updated_at=now() WHERE wo_no=$1`, w.No, w.Device, w.Serial, w.Problem, w.LaborItem, w.EstimateCents)
	return err
}

var ErrBadMove = errors.New("status change not allowed")

// MoveWorkOrder changes status if the move is allowed, logging it. pickup
// allows RP -> PU (checkout only).
func (s *Store) MoveWorkOrder(ctx context.Context, no, to, note, user, terminal string, pickup bool) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var from string
	if err := tx.QueryRow(ctx, `SELECT status FROM work_orders WHERE wo_no=$1 FOR UPDATE`, no).Scan(&from); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	ok := pickup && from == "RP" && to == "PU"
	for _, n := range woNext[from] {
		if n == to {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("%w: %s to %s", ErrBadMove, from, to)
	}
	if _, err := tx.Exec(ctx, `UPDATE work_orders SET status=$2, updated_at=now() WHERE wo_no=$1`, no, to); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO work_order_log (wo_no, from_status, to_status, note, username, terminal)
		VALUES ($1,$2,$3,$4,$5,$6)`, no, from, to, note, user, terminal); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) WorkOrderLog(ctx context.Context, no string) ([]WOLogEntry, error) {
	rows, err := s.DB.Query(ctx, `SELECT from_status, to_status, note, username, terminal, at FROM work_order_log
		WHERE wo_no=$1 ORDER BY id`, no)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WOLogEntry
	for rows.Next() {
		var e WOLogEntry
		if err := rows.Scan(&e.From, &e.To, &e.Note, &e.User, &e.Terminal, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
