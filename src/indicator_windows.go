package main

// newIndicator must stay cheap: status calls it to read Level.
func newIndicator() Indicator {
	return noIndicator{"the on-screen indicator is not available in this build"}
}
