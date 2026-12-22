package system

import (
	"time"

	"golang.org/x/sys/unix"
)

// ClockSynchronized asks the kernel, without changing anything, whether a
// time server keeps the clock right: systemd counts it as synchronized
// while the largest possible error stays below 16 seconds (timedatectl).
func ClockSynchronized() (bool, error) {
	var state unix.Timex
	if _, err := unix.Adjtimex(&state); err != nil {
		return false, err
	}
	return time.Duration(state.Maxerror)*time.Microsecond < 16*time.Second, nil
}
