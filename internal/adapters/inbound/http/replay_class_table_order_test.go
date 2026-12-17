package http

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The ADR's class table lists its slugs in byte order, and the totals line above it counts the
// rows it holds, so a new row lands where a reader looks for it and the totals stay true.
func TestTheADRClassTableIsSortedAndItsTotalsLineCountsItsRows(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/docs/adr/0046-idempotency-replay-classes.md")
	if err != nil {
		t.Fatalf("the ADR with the class table: %v", err)
	}
	row := regexp.MustCompile("(?m)^\\| `([a-z0-9-]+)` \\| \\d{3} \\| (FINAL|OUTCOME|RETRYABLE) \\|")
	rows := row.FindAllStringSubmatch(string(raw), -1)
	if len(rows) == 0 {
		t.Fatal("no class table row found: the test would pass on nothing")
	}
	count := map[string]int{}
	for i, m := range rows {
		count[m[2]]++
		if i > 0 && rows[i-1][1] >= m[1] {
			t.Errorf("row %q follows %q: the table is not in byte order", m[1], rows[i-1][1])
		}
	}
	totals := regexp.MustCompile(`(\d+) problem types: (\d+) FINAL, (\d+) OUTCOME, (\d+) RETRYABLE\.`).FindStringSubmatch(string(raw))
	if totals == nil {
		t.Fatal("the totals line \"N problem types: a FINAL, b OUTCOME, c RETRYABLE.\" is missing")
	}
	want := []int{len(rows), count["FINAL"], count["OUTCOME"], count["RETRYABLE"]}
	for i, label := range []string{"problem types", "FINAL", "OUTCOME", "RETRYABLE"} {
		if got, _ := strconv.Atoi(totals[i+1]); got != want[i] {
			t.Errorf("the totals line says %d %s, the table holds %d", got, label, want[i])
		}
	}
}
