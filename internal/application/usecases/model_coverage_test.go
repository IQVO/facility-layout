package usecases_test

import (
	"sort"
	"sync"
	"testing"
)

// modelCoverage counts what a run of a model-based test exercised (Hughes, "How to Specify It!", section 4:
// test your generators). A nil *modelCoverage counts nothing, so the plain model test and its coverage test
// share one runner. The counters sum over every rapid test case of the run.
type modelCoverage struct {
	mu      sync.Mutex
	actions map[string]int
	states  map[string]int
}

func newModelCoverage() *modelCoverage {
	return &modelCoverage{actions: map[string]int{}, states: map[string]int{}}
}

// action records that a command ran with the given outcome label.
func (c *modelCoverage) action(name string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.actions[name]++
}

// state records that the aggregate was observed in the given state.
func (c *modelCoverage) state(name string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.states[name]++
}

// require fails the test unless every listed action outcome ran and every listed state was reached.
func (c *modelCoverage) require(t *testing.T, actions, states []string) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var missing []string
	for _, a := range actions {
		if c.actions[a] == 0 {
			missing = append(missing, "action "+a)
		}
	}
	for _, s := range states {
		if c.states[s] == 0 {
			missing = append(missing, "state "+s)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("the generators never reached: %v (actions %v, states %v)", missing, c.actions, c.states)
	}
}
