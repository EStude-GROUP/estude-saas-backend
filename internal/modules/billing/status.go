// Package billing sells SaaS plans through payOS. Prices, proration and all state
// changes are decided in PostgreSQL (migration control/012_billing.sql); this
// package validates input, talks to payOS and orchestrates fulfilment.
package billing

import "strings"

const (
	StatusPending   = "PENDING"
	StatusPaid      = "PAID"
	StatusCancelled = "CANCELLED"
	StatusExpired   = "EXPIRED"
)

// CanTransition is the order state machine. PAID is terminal; a PENDING order can
// be paid, cancelled or expired; a late payment on a cancelled/expired order is
// honoured (the money was received) and moves it to PAID.
func CanTransition(from, to string) bool {
	switch from {
	case StatusPending:
		return to == StatusPaid || to == StatusCancelled || to == StatusExpired
	case StatusCancelled, StatusExpired:
		return to == StatusPaid
	}
	return false
}

// Action is what reconciliation does with a payOS payment-link status.
type Action int

const (
	ActionNone Action = iota
	ActionSettle
	ActionCancel
	ActionExpire
)

// MapGatewayStatus maps a payOS status to a local action. Only PAID with the full
// amount settles; partial payments (UNDERPAID) never activate a plan.
func MapGatewayStatus(status string, amount, amountPaid int64) Action {
	switch strings.ToUpper(status) {
	case "PAID":
		if amountPaid == amount && amount > 0 {
			return ActionSettle
		}
	case "CANCELLED":
		return ActionCancel
	case "EXPIRED":
		return ActionExpire
	}
	return ActionNone
}
