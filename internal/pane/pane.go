// Package pane defines active-view ownership inside the console terminal program.
package pane

import (
	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/session"
)

// ID identifies a stable navigation destination, not a changing list index.
type ID uint8

const (
	// Overview summarizes current native host observations.
	Overview ID = iota
	// Processes displays a lifetime-qualified process forest.
	Processes
	// Files browses explicitly granted native filesystem roots.
	Files
	// Services inspects native services and separately granted control.
	Services
	// Packages views offline provider-qualified package facts.
	Packages
	// Network displays native network observations.
	Network
	// Identity displays native account and effective identity observations.
	Identity
	// Capabilities explains native facility and policy availability.
	Capabilities
	// Diagnostics displays broker health and transient history context.
	Diagnostics
	// Count bounds supported navigation destinations.
	Count
)

// String returns the human navigation label.
func (id ID) String() string {
	switch id {
	case Overview:
		return "Overview"
	case Processes:
		return "Processes"
	case Files:
		return "Files"
	case Services:
		return "Services"
	case Packages:
		return "Packages"
	case Network:
		return "Network"
	case Identity:
		return "Identity"
	case Capabilities:
		return "Capabilities"
	case Diagnostics:
		return "Diagnostics"
	case Count:
		return "Unknown"
	}
	return "Unknown"
}

// Valid reports whether the destination names a supported view, not the sentinel.
func (id ID) Valid() bool {
	return id < Count
}

// Pane owns its active asynchronous work, native cursors, and displayed state.
// Background commands return messages; only Update may mutate presentation state.
// Implementations are pointer-owned: Update mutates and returns the same receiver.
type Pane interface {
	tea.Model
	Resize(int, int)
	Bind(*session.Session) tea.Cmd
	Close() tea.Cmd
	CapturesInput() bool
}
