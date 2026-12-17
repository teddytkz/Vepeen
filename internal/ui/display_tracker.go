package ui

// displayTracker decides when a polled display signature has settled enough
// to trigger a window refit. Pure logic (no Win32, no Fyne) so it can be
// unit-tested directly; the Windows watcher feeds it one signature per poll.
//
// An RDP mode switch settles over several intermediate steps, so a refit is
// only requested after the same new signature is seen for stablePolls
// consecutive polls while the window is visible. A hidden (tray) window keeps
// counting, so it refits on the first poll after it is shown again.
type displayTracker struct {
	applied [6]int32
	pending [6]int32
	stable  int
	primed  bool
}

const stablePolls = 3

// poll records one observation and reports whether a refit should run now.
func (t *displayTracker) poll(sig [6]int32, visible bool) bool {
	if !t.primed {
		t.applied = sig
		t.pending = sig
		t.primed = true
		return false
	}
	switch {
	case sig == t.applied:
		t.pending = sig
		t.stable = 0
		return false
	case sig == t.pending:
		t.stable++
		if t.stable >= stablePolls && visible {
			t.applied = sig
			t.stable = 0
			return true
		}
		return false
	default:
		t.pending = sig
		t.stable = 1
		return false
	}
}
