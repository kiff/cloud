package handlers

import (
	"context"
	"errors"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
)

type unreadControls struct{ domain.ControlStore }

func (unreadControls) ListActive(context.Context, string) ([]domain.Control, error) {
	return nil, errors.New("unread")
}

// A control is recorded only with the posture of the one it replaces: where that can't be read, none is recorded, and the error is
// said.
func TestNoControlIsRecordedWhereTheOneInForceCantBeRead(t *testing.T) {
	ctx, store := context.Background(), domain.NewMemoryControlStore()
	first := domain.Control{ID: "c1", TenantID: "t", Domain: "shop", Entity: "Order", Actions: []string{"A"}, Status: "active", Mode: domain.ControlModeEnforce}
	if err := store.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	again := domain.Control{ID: "c2", TenantID: "t", Domain: "shop", Entity: "Order", Actions: []string{"A", "B"}, Status: "active", Mode: domain.ControlModeObserve}
	if err := activateControl(ctx, unreadControls{store}, again); err == nil {
		t.Error("no error where the control in force can't be read")
	}
	if list, _ := store.List(ctx, "t"); len(list) != 1 || list[0].ID != "c1" || list[0].Status != "active" {
		t.Errorf("recorded all the same: %+v", list)
	}
	if err := activateControl(ctx, store, again); err != nil {
		t.Fatal(err)
	}
	if now, _ := domain.ActiveControls(ctx, store, "t"); len(now) != 1 || now[0].ID != "c2" || now[0].Mode != domain.ControlModeEnforce {
		t.Errorf("once it's read: %+v", now)
	}
}
