package sim

import "github.com/nsgo-dev/aether-game/pkg/protocol"

// rendered is the zh-CN text of a coded notice (protocol.Noticef) the way the client shows it; free text is returned unchanged.
func rendered(notice string) string { return protocol.RenderNotice(notice) }

// hasReason reports whether notice is the reason notice domain/code (protocol.ReasonNotice).
func hasReason(notice, domain string, code uint8) bool {
	r, ok := protocol.ReasonOf(notice)
	return ok && r.Domain == domain && r.Code == code
}
