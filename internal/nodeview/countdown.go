package nodeview

// ExitDelay is the number of seconds between the end of the tree and the exit of runtree with --exit-on-finish: the
// people who watch the window see the result, and they can stay
const ExitDelay = 10

// Countdown is the state of the exit countdown of runtree --exit-on-finish
type Countdown struct {
	left     int // the seconds left, while counting
	counting bool
	Stay     bool // the user stays: no countdown anymore
}

// Tick is called every second, it tells if the root node is finished. It returns the seconds left until the exit (-1:
// no countdown), and if it is time to exit. The countdown stops when the root is started again (e.g. Re-run).
func (c *Countdown) Tick(finished bool) (left int, exit bool) {
	switch {
	case c.Stay || !finished:
		c.counting = false
		return -1, false
	case !c.counting:
		c.counting, c.left = true, ExitDelay
	default:
		c.left--
	}
	return c.left, c.left <= 0
}
