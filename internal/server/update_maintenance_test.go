package server

import (
	"testing"
	"time"
)

func TestMaintenanceWaitsForUpdateCommit(t *testing.T) {
	a := new(App)
	a.updateHeld.Store(true)
	started := make(chan struct{})
	a.AfterUpdateGate(t.Context(), func() { close(started) })
	select {
	case <-started:
		t.Fatal("maintenance ran during activation")
	case <-time.After(300 * time.Millisecond):
	}
	a.updateHeld.Store(false)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("maintenance failed to start")
	}
}
