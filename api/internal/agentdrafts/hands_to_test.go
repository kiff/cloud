package agentdrafts_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
)

// A draft that takes a waiting one's place hands the work to the same agents: its person read the first one's.
func TestAReplacementHandsTheWorkToTheSame(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	to := []agentdrafts.HandsTo{{AgentID: "billing-1", Name: "Billing", What: agentdrafts.HandsResult}}
	old := agentdrafts.D{TenantID: "t", AgentID: "rae", Status: agentdrafts.Draft, Version: "v", ExpiresAt: now.Add(time.Hour), HandsTo: to}
	next := agentdrafts.D{TenantID: "t", AgentID: "rae", Replaces: &agentdrafts.Replacement{Version: "v"}, HandsTo: to}
	if err := agentdrafts.Replaceable(old, next, now); err != nil {
		t.Errorf("the same: %v", err)
	}
	for name, hs := range map[string][]agentdrafts.HandsTo{"none": nil, "another": {{AgentID: "stock-1", Name: "Stock", What: agentdrafts.HandsResult}}} {
		next.HandsTo = hs
		if err := agentdrafts.Replaceable(old, next, now); !errors.Is(err, agentdrafts.ErrState) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
