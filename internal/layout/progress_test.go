package layout

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestHeartbeatReportsUntilStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		n := 0
		stop := heartbeat(func() { n++ })
		time.Sleep(3*progressInterval + progressInterval/2)
		stop()
		time.Sleep(3 * progressInterval)
		stop() // stopping twice is safe
		if n != 3 {
			t.Errorf("reports = %d, want 3", n)
		}
	})
}
