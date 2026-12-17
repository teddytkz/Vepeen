package ui

import "testing"

var (
	sigA = [6]int32{0, 0, 1920, 1080, 1, 96}
	sigB = [6]int32{0, 0, 1280, 720, 1, 96}
	sigC = [6]int32{0, 0, 2560, 1440, 1, 120}
	// Same geometry as sigA, DPI only (the RDP reconnect case).
	sigADPI = [6]int32{0, 0, 1920, 1080, 1, 144}
)

func TestDisplayTracker(t *testing.T) {
	// First poll only primes; unchanged signature never refits.
	tr := &displayTracker{}
	if tr.poll(sigA, true) {
		t.Fatal("first poll must not refit")
	}
	for i := 0; i < 5; i++ {
		if tr.poll(sigA, true) {
			t.Fatal("unchanged signature must not refit")
		}
	}

	// New signature: refit only on the 3rd identical poll.
	if tr.poll(sigB, true) {
		t.Fatal("1st poll of new signature must not refit")
	}
	if tr.poll(sigB, true) {
		t.Fatal("2nd poll of new signature must not refit")
	}
	if !tr.poll(sigB, true) {
		t.Fatal("3rd poll of new signature must refit")
	}
	if tr.poll(sigB, true) {
		t.Fatal("refit must fire once, not on every poll")
	}

	// Flapping through an intermediate mode restarts the stability count.
	tr2 := &displayTracker{}
	tr2.poll(sigA, true)
	tr2.poll(sigB, true)
	tr2.poll(sigB, true)
	tr2.poll(sigC, true) // intermediate step changes again
	tr2.poll(sigC, true)
	if !tr2.poll(sigC, true) {
		t.Fatal("must refit once the final mode is stable for 3 polls")
	}

	// Hidden window: stability accumulates but refit waits for visibility,
	// then fires on the first visible poll with the same signature.
	tr3 := &displayTracker{}
	tr3.poll(sigA, true)
	for i := 0; i < 4; i++ {
		if tr3.poll(sigB, false) {
			t.Fatal("hidden window must not refit")
		}
	}
	if !tr3.poll(sigB, true) {
		t.Fatal("must refit on first poll after the window is shown again")
	}

	// DPI-only change (same resolution) must still trigger a refit.
	tr4 := &displayTracker{}
	tr4.poll(sigA, true)
	if tr4.poll(sigADPI, true) {
		t.Fatal("DPI-only change must wait for stability like any other")
	}
	if tr4.poll(sigADPI, true) {
		t.Fatal("DPI-only change must wait for stability like any other")
	}
	if !tr4.poll(sigADPI, true) {
		t.Fatal("DPI-only change must refit once stable")
	}
}
