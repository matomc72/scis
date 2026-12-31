// Package pay is the card reader layer. Real processing (Ingenico Lane
// through Datacap) is the last thing built; until then the SIMULATED reader
// answers every charge, and it refuses to run in PROD.
package pay

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
)

type Status string

const (
	Approved  Status = "APPROVED"
	Declined  Status = "DECLINED"
	Partial   Status = "PARTIAL"
	Cancelled Status = "CANCELLED"
	Timeout   Status = "TIMEOUT"
	Offline   Status = "OFFLINE"
)

type Result struct {
	Status        Status
	ApprovedCents int64
	Brand, Last4  string
	AuthCode      string
	Message       string // shown on line 22
	Simulated     bool
}

// Outcome is what the person at the terminal picks on the simulator pop-up.
type Outcome struct{ Code, Text string }

var Outcomes = []Outcome{
	{"APPROVE", "FULL AMOUNT"},
	{"DECLINE-NSF", "INSUFFICIENT FUNDS"},
	{"DECLINE-EXP", "EXPIRED CARD"},
	{"PARTIAL", "HALF THE AMOUNT APPROVED"},
	{"CANCEL", "CUSTOMER PRESSED CANCEL"},
	{"TIMEOUT", "PINPAD DOES NOT ANSWER"},
	{"OFFLINE", "PROCESSOR DOWN"},
}

// ErrRefusedInProd stops the simulator from ever taking money in PROD.
var ErrRefusedInProd = errors.New("P01E SIMULATED READER REFUSED IN PROD")

// Simulator decides charges without touching any processor.
type Simulator struct {
	Env  string
	Auto bool // AUTO: amounts ending .01 decline, .02 time out, else approve
}

// AutoOutcome is the AUTO-mode rule.
func AutoOutcome(amountCents int64) string {
	switch amountCents % 100 {
	case 1:
		return "DECLINE-NSF"
	case 2:
		return "TIMEOUT"
	}
	return "APPROVE"
}

var testBrands = []struct{ brand, last4 string }{
	{"VISA", "4242"}, {"MASTERCARD", "4444"}, {"DISCOVER", "1117"}, {"AMEX", "8431"},
}

func pick(n int64) int64 {
	v, _ := rand.Int(rand.Reader, big.NewInt(n))
	return v.Int64()
}

// Charge returns the result for an outcome code.
func (s Simulator) Charge(amountCents int64, outcome string) (Result, error) {
	if s.Env == "PROD" {
		return Result{}, ErrRefusedInProd
	}
	if amountCents <= 0 {
		return Result{}, errors.New("amount must be more than zero")
	}
	if s.Auto || outcome == "" {
		outcome = AutoOutcome(amountCents)
	}
	b := testBrands[pick(int64(len(testBrands)))]
	r := Result{Brand: b.brand, Last4: b.last4, Simulated: true}
	switch outcome {
	case "APPROVE":
		r.Status, r.ApprovedCents = Approved, amountCents
	case "PARTIAL":
		r.Status, r.ApprovedCents = Partial, amountCents/2
		if r.ApprovedCents == 0 {
			r.Status, r.ApprovedCents = Declined, 0
		}
	case "DECLINE-NSF":
		r.Status, r.Message = Declined, "P02E CARD DECLINED - INSUFFICIENT FUNDS"
	case "DECLINE-EXP":
		r.Status, r.Message = Declined, "P03E CARD DECLINED - EXPIRED CARD"
	case "CANCEL":
		r.Status, r.Message = Cancelled, "P04W CUSTOMER CANCELLED ON PINPAD"
	case "TIMEOUT":
		r.Status, r.Message = Timeout, "P05E NO RESPONSE FROM PINPAD - TRY AGAIN"
	case "OFFLINE":
		r.Status, r.Message = Offline, "P06E PROCESSOR OFFLINE - USE ANOTHER TENDER"
	default:
		return Result{}, fmt.Errorf("unknown outcome %q", outcome)
	}
	if r.ApprovedCents > 0 {
		r.AuthCode = fmt.Sprintf("SIM%03d", pick(1000))
		if r.Status == Partial {
			r.Message = "P07W PARTIAL APPROVAL - COLLECT THE REST"
		} else {
			r.Message = "P00I APPROVED " + r.AuthCode
		}
	}
	return r, nil
}
