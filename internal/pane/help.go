package pane

// HelpBinding describes one keyboard action in a pane's on-demand help modal.
// All fields are presentation text, never native observations or prompt values.
type HelpBinding struct {
	Keys   string
	Action string
	Group  string
}
