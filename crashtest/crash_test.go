package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Adeeshalytics/SendOnce/gateway"
)

func memory(uint64) gateway.Store { return gateway.NewMemStore() }

func TestThousandRuns(t *testing.T) {
	if failed := report(runAll(1, 1000, "", memory)); failed > 0 {
		t.Errorf("%d runs failed", failed)
	}
}

func TestPlantedBugsAreCaught(t *testing.T) {
	for _, bug := range []string{bugResend, bugTimeout} {
		caught := 0
		for _, r := range runAll(1, 1000, bug, memory) {
			if len(r.problems) > 0 {
				caught++
			}
		}
		t.Logf("%s: caught in %d of 1000 runs", bug, caught)
		if caught == 0 {
			t.Errorf("%s was not caught", bug)
		}
	}
}

func TestSameSeedSameRun(t *testing.T) {
	for seed := range uint64(50) {
		a, b := simulate(seed, memory(0), ""), simulate(seed, memory(0), "")
		if !reflect.DeepEqual(a.trace, b.trace) {
			t.Fatalf("seed %d gave two different runs", seed)
		}
	}
}

// A worker freezes after its last lease check. While it sleeps, the action is
// finished by others. Then it wakes up and sends anyway.
func TestPausedWorker(t *testing.T) {
	for _, tt := range []struct {
		name    string
		keys    bool
		charges int
	}{
		{"with provider keys the late send is harmless", true, 1},
		{"KNOWN LIMIT: without keys, a release plus a late send charges twice", false, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(1, gateway.NewMemStore(), "")
			w.calm, w.keys = true, tt.keys
			slow, other := w.newWorker(), w.newWorker()
			w.onPause = func() {
				w.advance(5 * time.Minute)
				w.recover(other) // expired SENDING becomes UNKNOWN
				w.advance(5 * time.Minute)
				w.recover(other) // resends with the key, or looks it up
				if !tt.keys {
					w.release(other, true)
					w.submit(other, `{"amount":1}`)
				}
			}
			w.submit(slow, `{"amount":1}`)
			if len(w.charges) != tt.charges || w.current().State != gateway.Succeeded {
				t.Errorf("charges = %d, state = %s, want %d and SUCCEEDED\n%s", len(w.charges), w.current().State,
					tt.charges, strings.Join(w.trace, "\n"))
			}
		})
	}
}
