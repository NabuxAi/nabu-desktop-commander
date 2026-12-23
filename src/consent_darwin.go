package main

import "context"

// osConfirm: see confirmSpec for the answers it may give.
func osConfirm(ctx context.Context, c confirmSpec) string { return "unavailable" }

// osConsent says how this computer can ask for approval ("dialog", "terminal"
// or "none") and, when it cannot, why. Cheap, shows nothing.
func osConsent() (kind, problem string) {
	return "none", "This build cannot ask for approval on this computer yet."
}
