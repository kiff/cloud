package auth_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// ListBySubject is a person's devices on one account, removed ones too,
// newest first: what their own export lists.
func TestMemoryDevicesListBySubject(t *testing.T) {
	ctx := context.Background()
	st := auth.NewMemoryDeviceStore()
	at := func(m int) time.Time { return time.Date(2026, 12, 9, 10, m, 0, 0, time.UTC) }
	for _, d := range []auth.ApprovalDevice{
		{ID: "dev_1", Tenant: "t1", Subject: "alice", Name: "Pixel", Platform: "android", PublicKey: p256(t), CreatedAt: at(1)},
		{ID: "dev_2", Tenant: "t1", Subject: "alice", Name: "iPhone", Platform: "ios", PublicKey: p256(t), CreatedAt: at(2)},
		{ID: "dev_3", Tenant: "t1", Subject: "bob", Name: "Mac", Platform: "macos", PublicKey: p256(t), CreatedAt: at(3)},
		{ID: "dev_4", Tenant: "t2", Subject: "alice", Name: "PC", Platform: "windows", PublicKey: p256(t), CreatedAt: at(4)},
	} {
		if err := st.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Revoke(ctx, "dev_1", at(9)); err != nil {
		t.Fatal(err)
	}
	got, err := st.ListBySubject(ctx, "t1", "alice")
	var ids []string
	for _, d := range got {
		ids = append(ids, d.ID)
	}
	if err != nil || strings.Join(ids, ",") != "dev_2,dev_1" || got[1].RevokedAt == nil {
		t.Fatalf("alice on t1 = %v %v, want dev_2,dev_1 with dev_1 removed", ids, err)
	}
	if got, _ := st.ListBySubject(ctx, "t1", "carol"); got == nil || len(got) != 0 {
		t.Fatalf("nobody's = %#v, want an empty list", got)
	}
}
