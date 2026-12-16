package nodeview

import "testing"

// The countdown starts when the root node is finished, it exits ExitDelay seconds later; it stops when the root is
// started again (and starts again when it finishes again), and never exits after Stay open
func TestCountdown(t *testing.T) {
	var c Countdown
	if left, exit := c.Tick(false); left != -1 || exit {
		t.Errorf("before the end: %d %v", left, exit)
	}
	for i := ExitDelay; i > 1; i-- {
		if left, exit := c.Tick(true); left != i || exit {
			t.Fatalf("%d seconds left: %d %v", i, left, exit)
		}
	}
	if left, exit := c.Tick(false); left != -1 || exit { // Re-run
		t.Errorf("after the re-run: %d %v", left, exit)
	}
	for i := ExitDelay; i > 0; i-- {
		if left, _ := c.Tick(true); left != i {
			t.Fatalf("again, %d seconds left: %d", i, left)
		}
	}
	if left, exit := c.Tick(true); left != 0 || !exit {
		t.Errorf("at the end: %d %v", left, exit)
	}

	c = Countdown{}
	c.Tick(true)
	c.Stay = true
	for i := 0; i < 2*ExitDelay; i++ {
		if left, exit := c.Tick(true); left != -1 || exit {
			t.Fatalf("after Stay open: %d %v", left, exit)
		}
	}
}
