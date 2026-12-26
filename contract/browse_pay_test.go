package contract

import "testing"

func TestTheBrowsersPayIsReadByItsServedName(t *testing.T) {
	for _, name := range []string{"browse_pay", "browse_pay_k3x9", "browse_pay_0000"} {
		if !IsBrowsePay(name) || LooksBrowsePay(name) {
			t.Errorf("%q: IsBrowsePay %v, LooksBrowsePay %v", name, IsBrowsePay(name), LooksBrowsePay(name))
		}
	}
	for _, name := range []string{"browse_pay_K3X9", "browse_pay_k3x", "browse_pay_k3x9a", "browse_pay_", "browse_pay_k3x9_2", "Browse_pay", "BROWSE_PAY_K3X9"} {
		if IsBrowsePay(name) || !LooksBrowsePay(name) {
			t.Errorf("%q: IsBrowsePay %v, LooksBrowsePay %v", name, IsBrowsePay(name), LooksBrowsePay(name))
		}
	}
	for _, name := range []string{"browse_checkout", "browse_open_k3x9", "pay", "x_browse_pay", "browse_payment", "browse_payments_list", ""} {
		if IsBrowsePay(name) || LooksBrowsePay(name) {
			t.Errorf("%q: IsBrowsePay %v, LooksBrowsePay %v", name, IsBrowsePay(name), LooksBrowsePay(name))
		}
	}
}

// The page tool beside a pay is the one of its own connection, by the grant's mark both end in.
func TestActBesidePayIsOfTheSameConnection(t *testing.T) {
	for pay, act := range map[string]string{"browse_pay": "browse_act", "browse_pay_k3x9": "browse_act_k3x9", "browse_pay_K3X9": "", "browse_payment": "", "refund": "", "": ""} {
		if got := ActBesidePay(pay); got != act {
			t.Errorf("%q: %q, want %q", pay, got, act)
		}
	}
}
