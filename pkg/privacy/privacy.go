// Package privacy defines admin visibility modes for bot data vs logic.
package privacy

// Mode is an admin visibility mode for a template or tenant.
type Mode string

const (
	// AdminOpen — admin may monitor LLM requests and session data (e.g. IT company).
	AdminOpen Mode = "admin_open"
	// AdminBlind — admin sees bot logic only; session data needs per-agent keys.
	AdminBlind Mode = "admin_blind"
	// AdminGrant — blind by default; user may grant one agent/session temporarily.
	AdminGrant Mode = "admin_grant"
)

// Valid reports whether m is a known mode.
func (m Mode) Valid() bool {
	switch m {
	case AdminOpen, AdminBlind, AdminGrant:
		return true
	default:
		return false
	}
}

// Policy is attached to a template or tenant.
type Policy struct {
	Mode Mode `json:"mode"`
	// AdminMayReadLogic is always true for operators; kept explicit for audits.
	AdminMayReadLogic bool `json:"admin_may_read_logic"`
	// AdminMayReadData without a per-agent grant.
	AdminMayReadData bool `json:"admin_may_read_data"`
}

// ForMode returns the default Policy for mode.
func ForMode(mode Mode) Policy {
	p := Policy{Mode: mode, AdminMayReadLogic: true}
	switch mode {
	case AdminOpen:
		p.AdminMayReadData = true
	case AdminBlind, AdminGrant:
		p.AdminMayReadData = false
	}
	return p
}

// MayDecryptData reports whether admin may decrypt session payloads without a grant.
func (p Policy) MayDecryptData() bool {
	return p.AdminMayReadData
}

// RequiresGrant is true when data access needs an explicit user grant.
func (p Policy) RequiresGrant() bool {
	return p.Mode == AdminGrant || p.Mode == AdminBlind
}
