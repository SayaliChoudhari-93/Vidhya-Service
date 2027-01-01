package learning

// Course fees. Only Premium Pro courses cost money, paid to the company
// (pro.go). Until a real payment gateway is set up,
// LEARNING_PAYMENT_GATEWAY is empty: the student pays the company's UPI ID
// and types the transaction reference, which the platform admin checks
// before approving. "demo" records a test payment that moves no money
// (local and test only); the admin still approves.

import (
	"crypto/rand"
	"fmt"
)

// Payment gateways.
const (
	GatewayNone = ""
	GatewayDemo = "demo"
)

// MaxPricePaise caps a course fee (₹1,00,000).
const MaxPricePaise = 10_000_000

// SetPaymentGateway chooses how families pay online ("" for none).
func (s *Service) SetPaymentGateway(g string) { s.gateway = g }

// PaysOnline reports whether families can pay online.
func (s *Service) PaysOnline() bool { return s.gateway != GatewayNone }

// Rupees formats paise for people: 1000 -> "Rs. 10", 1050 -> "Rs. 10.50".
func Rupees(p int) string {
	if p%100 == 0 {
		return fmt.Sprintf("Rs. %d", p/100)
	}
	return fmt.Sprintf("Rs. %d.%02d", p/100, p%100)
}

// receiptNo is a random reference "LC-YYYYMMDD-XXXXXX" (a test payment's).
func (s *Service) receiptNo() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return "LC-" + s.now().In(ist).Format("20060102") + "-" + string(b)
}
