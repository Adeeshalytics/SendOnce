package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/Adeeshalytics/SendOnce/gateway"
)

func main() {
	runs := flag.Int("runs", 1000, "number of seeded runs")
	seed := flag.Uint64("seed", 1, "first seed")
	bug := flag.String("bug", "", "plant a bug: "+bugResend+" or "+bugTimeout)
	useFirestore := flag.Bool("firestore", false, "use the Firestore emulator instead of memory")
	verbose := flag.Bool("v", false, "print the full trace of every run")
	flag.Parse()

	newStore := func(uint64) gateway.Store { return gateway.NewMemStore() }
	if *useFirestore {
		if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
			fmt.Println("FIRESTORE_EMULATOR_HOST must be set, so this never touches a real database")
			os.Exit(2)
		}
		c, err := firestore.NewClient(context.Background(), "demo-sendonce")
		if err != nil {
			fmt.Println(err)
			os.Exit(2)
		}
		defer c.Close()
		batch := time.Now().UnixNano()
		newStore = func(s uint64) gateway.Store {
			return gateway.NewFirestoreStore(c, fmt.Sprintf("crash-%d-%d", batch, s))
		}
	}

	results := runAll(*seed, *runs, *bug, newStore)
	if *verbose {
		for _, r := range results {
			fmt.Printf("seed %d (keys=%v)\n  %s\n", r.seed, r.keys, strings.Join(r.trace, "\n  "))
		}
	}
	if report(results) > 0 {
		os.Exit(1)
	}
}

func runAll(first uint64, runs int, bug string, newStore func(uint64) gateway.Store) []result {
	results := make([]result, runs)
	slots := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i := range results {
		slots <- struct{}{}
		wg.Go(func() {
			seed := first + uint64(i)
			results[i] = simulate(seed, newStore(seed), bug)
			<-slots
		})
	}
	wg.Wait()
	return results
}

func report(results []result) (failed int) {
	states := map[bool]map[gateway.State]int{true: {}, false: {}}
	released, extra, confirmed := 0, 0, 0
	for _, r := range results {
		states[r.keys][r.final.State]++
		if r.final.Confirmation != nil {
			confirmed++
		}
		if len(r.final.Releases) > 0 {
			released++
			if r.charges > 1 {
				extra++
			}
		}
		if len(r.problems) > 0 {
			failed++
			if failed <= 5 {
				fmt.Printf("seed %d FAILED: %s\n", r.seed, strings.Join(r.problems, "; "))
			}
		}
	}
	fmt.Printf("runs: %d, failed: %d\n", len(results), failed)
	for _, keys := range []bool{true, false} {
		s := states[keys]
		total := 0
		for _, n := range s {
			total += n
		}
		if total == 0 {
			continue
		}
		fmt.Printf("provider keys %-5v runs %d, SUCCEEDED %d, FAILED %d, UNKNOWN %d (%.1f%%), stuck %d, never recorded %d\n", keys, total,
			s[gateway.Succeeded], s[gateway.Failed], s[gateway.Unknown], 100*float64(s[gateway.Unknown])/float64(total),
			s[gateway.Pending]+s[gateway.Sending], s[""])
	}
	fmt.Printf("runs with a human release: %d, of which charged more than once: %d (known limit)\n", released, extra)
	fmt.Printf("runs confirmed by a human: %d\n", confirmed)
	return failed
}
