package main

// publicDesktopOperation says which operations the public desktop_action tool
// and the public request listing accept: the four that tools/list names. The
// Android operations have their own way in, with their own approval.
func publicDesktopOperation(op string) bool {
	switch op {
	case "open_url", "search_web", "open_app", "open_folder":
		return true
	}
	return false
}

// withMobileSnapshot is where the answer about a phone request could carry its
// picture. It does not: whoever may read requests would then see the screen of
// the phone, also with a token that may only read. The owner opens the picture
// from the workspace, signed in (mobileAttachmentLink), and an AI that works
// with a phone gets its pictures from the tool phone, inside a control session.
func (g *Gateway) withMobileSnapshot(j *Job, res map[string]any) map[string]any { return res }
