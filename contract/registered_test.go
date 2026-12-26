package contract

import "testing"

func TestRegisteredIsTheCaseAsItsSent(t *testing.T) {
	const on = "https://planque.test/mcp/acc_1/grt_1"
	r, err := Registered("browse_open", on)
	if err != nil {
		t.Fatal(err)
	}
	if r.URL != on || r.Audience != on || r.VendorTool != "browse_open" || r.Mode != "relay" || r.App != "" || r.IdempotencyArg != "planque_op" {
		t.Errorf("%+v", r)
	}
	if _, err := Registered("browse_nothing", on); err == nil {
		t.Error("a case nobody wrote")
	}
}
