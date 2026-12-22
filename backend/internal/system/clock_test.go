package system

import "testing"

// Reading the kernel's state needs no rights and changes nothing; whether
// the test machine is synchronized does not matter.
func TestClockSynchronizedReads(t *testing.T) {
	if _, err := ClockSynchronized(); err != nil {
		t.Fatal(err)
	}
}
