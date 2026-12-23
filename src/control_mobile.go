package main

// W0 stub, owned by W2-mobile-gateway.
// publicDesktopOperation says which operations the public desktop_action tool and the public
// request listing accept. Wave 0 keeps today's behaviour; W2 narrows it to the four listed ones.
func publicDesktopOperation(op string) bool { return isDesktopOperation(op) }

// withMobileSnapshot lets a request_result answer carry a phone snapshot. Wave 0: unchanged.
func (g *Gateway) withMobileSnapshot(j *Job, res map[string]any) map[string]any { return res }
