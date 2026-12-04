package webpush

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// 1.83 (AP J): SendToReport says what became of a message of the personal
// Agent: delivered, failed with its error, or gone (404/410: the device is
// removed, no longer silently); without a device it says 0 at once.
func TestSendToReport183J(t *testing.T) {
	b := newBrowser(t)
	m, server, _ := fixture(t, b)
	if n := m.SendToReport("alex", Message{Title: "Agent", Body: "x", Tag: "personal-task-t1"}, func(Delivery) { t.Error("done without a device") }); n != 0 {
		t.Fatalf("devices without a subscription: %d", n)
	}
	if _, err := m.SubscribeApp("alex", "iPhone", AppAgent, b.subscription(server.URL+"/push/a")); err != nil {
		t.Fatal(err)
	}
	wait := func(status int) Delivery {
		t.Helper()
		b.mu.Lock()
		b.status = status
		b.mu.Unlock()
		got := make(chan Delivery, 1)
		if n := m.SendToReport("alex", Message{Title: "Agent", Body: "1 Aktion wartet", Tag: "personal-approvals-r1"}, func(d Delivery) { got <- d }); n != 1 {
			t.Fatalf("devices: %d", n)
		}
		select {
		case d := <-got:
			return d
		case <-time.After(10 * time.Second):
			t.Fatal("no report")
		}
		return Delivery{}
	}
	if d := wait(http.StatusCreated); d.Devices != 1 || d.Delivered != 1 || d.Failed != 0 || d.Error != "" {
		t.Fatalf("delivered: %+v", d)
	}
	if d := wait(http.StatusInternalServerError); d.Delivered != 0 || d.Failed != 1 || !strings.Contains(d.Error, "500") {
		t.Fatalf("failed: %+v", d)
	}
	if len(m.Devices("alex")) != 1 {
		t.Fatal("a device that failed once was removed")
	}
	if d := wait(http.StatusGone); d.Gone != 1 || d.Failed != 0 || len(m.Devices("alex")) != 0 {
		t.Fatalf("gone: %+v, devices %d", d, len(m.Devices("alex")))
	}
}
