package control

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/google/uuid"
	"testing"
)

func TestManualSubscriptionPolicy(t *testing.T) {
	current := Subscription{PlanID: uuid.New(), Revision: 7}
	for _, status := range []string{"ACTIVE", "TRIAL", "SUSPENDED", "EXPIRED"} {
		if err := validateManualSubscription(current, SubscriptionInput{PlanID: current.PlanID, Status: status, ExpectedRevision: 7}); err != nil {
			t.Fatal("same-plan status change rejected", err)
		}
		if err := validateManualSubscription(current, SubscriptionInput{PlanID: uuid.New(), Status: status, ExpectedRevision: 7}); !errors.Is(err, ErrManualPlanChange) {
			t.Fatal("manual plan change permitted", err)
		}
	}
	if err := validateManualSubscription(current, SubscriptionInput{PlanID: current.PlanID, ExpectedRevision: 6}); !errors.Is(err, saas.ErrConflict) {
		t.Fatal("stale revision permitted", err)
	}
}
