package server

import (
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

func TestStreamStartsWithEverything(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		time.Sleep(30 * time.Minute) // the newest view may be old, but its time is not
		s := r.live()
		event, _, err := s.next()
		if event != "view" || err != nil {
			t.Fatalf("the stream starts with %q, %v", event, err)
		}
		v := r.live().view()
		if v.Run == "" || v.Rev == 0 || v.Build != r.server.web.build || !v.Now.Equal(time.Now()) {
			t.Errorf("run %q, rev %d, build %q, now %v", v.Run, v.Rev, v.Build, v.Now)
		}
		if len(v.Rows) != 2 || level(v) != 45 || len(v.Power.Plugs) != 2 || len(v.Moods) != 1 || v.Music == nil || len(v.Accounts) != 2 {
			t.Errorf("something is missing: %+v", v)
		}
	})
}

func TestStreamSendsChangesAndBeats(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		s := r.live()
		s.view()
		start := time.Now()
		r.lamp.Report(lampAt(46))
		if v := s.view(); level(v) != 46 || time.Since(start) > 0 {
			t.Errorf("level %d after %v", level(v), time.Since(start))
		}
		// The same again makes a new snapshot, but no screen would look different.
		before := r.hub.Snapshot().Rev
		r.lamp.Report(lampAt(46))
		event, data, err := s.next()
		if event != "beat" || data == "" || err != nil || time.Since(start) != beatEvery {
			t.Errorf("after %v came %q %q %v", time.Since(start), event, data, err)
		}
		if r.hub.Snapshot().Rev == before {
			t.Error("the hub published nothing, so this proves nothing")
		}
	})
}

func TestRestartedHubReplacesTheView(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		s := r.live()
		first := s.view()
		if err := errors.Join(r.stopServer(), r.stopHub()); err != nil {
			t.Fatal(err)
		}
		for {
			if _, _, err := s.next(); err != nil {
				break // the stream ends with the server, so the client opens a new one
			}
		}
		again := newRig(t).live().view()
		if again.Run == first.Run || again.Run == "" || len(again.Rows) != len(first.Rows) || level(again) != 45 {
			t.Errorf("after a restart: run %q, before %q, rows %v", again.Run, first.Run, again.Rows)
		}
	})
}

func TestSlowClientGetsOnlyTheNewestView(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		slow, quick := r.live(), r.live()
		slow.view()
		quick.view()
		const last = 40
		for n := 1; n <= last; n++ {
			r.lamp.Report(lampAt(n))
			if got := level(quick.view()); got != n {
				t.Fatalf("the quick client got %d%%, want %d%%", got, n)
			}
			time.Sleep(100 * time.Millisecond)
		}
		views := 1
		for level(slow.view()) != last {
			views++
		}
		// One view was on its way when the client stopped reading, and one may wait in the buffer of the connection.
		if views > 3 {
			t.Errorf("the slow client got %d views of %d", views, last)
		}
	})
}

func TestDeadClientIsDropped(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		dead, other := r.live(), r.live()
		dead.view()
		other.view()
		for n := 1; n <= 20; n++ {
			r.lamp.Report(lampAt(n))
			start := time.Now()
			for level(other.view()) != n { // the view also changes when the mute lamp counts as silent
			}
			if took := time.Since(start); took > 0 {
				t.Fatalf("the other client waited %v", took)
			}
			time.Sleep(time.Second)
		}
		for range 5 {
			if _, _, err := dead.next(); err != nil {
				if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Errorf("the dead client's stream ends with %v", err)
				}
				return
			}
		}
		t.Error("the server still sends to a client that took nothing for 20 seconds")
	})
}

func TestStreamOutlivesEveryTimeout(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		s := r.live()
		s.view()
		start := time.Now()
		for time.Since(start) < 10*time.Minute {
			if _, _, err := s.next(); err != nil {
				t.Fatalf("the stream ended after %v: %v", time.Since(start), err)
			}
		}
	})
}

func TestHealthFollowsTheHub(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		if a := r.wants(200, "GET", "/health", ""); a.body != "ok\n" {
			t.Errorf("health says %q", a.body)
		}
		time.Sleep(time.Hour)
		r.wants(200, "GET", "/health", "")
		if err := r.stopHub(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(quietFor + time.Second)
		r.wants(503, "GET", "/health", "")
		r.wants(503, "POST", "/api/things/lamp", `{"on":true}`)
	})
}

func TestStopEndsOpenStreams(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		s := r.live()
		s.view()
		start := time.Now()
		if err := r.stopServer(); err != nil {
			t.Error(err)
		}
		if took := time.Since(start); took > stopWithin {
			t.Errorf("the server took %v to stop", took)
		}
		if _, _, err := s.next(); err == nil {
			t.Error("the stream goes on after the server stopped")
		}
	})
}

func TestPanicEndsOnlyItsRequest(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		signIns := r.server.SignIns
		r.server.SignIns = nil // the next sign-in runs into it
		if _, err := r.client.Get("http://hearth.example.com/login/google"); err == nil {
			t.Fatal("nothing panicked")
		}
		r.server.SignIns = signIns
		synctest.Wait()
		r.wants(202, "POST", "/api/things/lamp", `{"level":30}`)
	})
}
