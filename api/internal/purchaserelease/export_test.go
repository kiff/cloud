package purchaserelease

// WithBeforeRecheck runs f inside the release's transaction, before the case
// is read again: a test changes the case there.
func WithBeforeRecheck(s Sweep, f func()) Sweep {
	s.beforeRecheck = f
	return s
}
