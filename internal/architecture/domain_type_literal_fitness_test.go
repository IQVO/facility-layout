package architecture

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// domainCloudEventTypeLiteral matches the fleet's CloudEvents `type` /
// `dataschema` namespace written as a string literal. Inside internal/domain
// the type is built ONLY by newBase (internal/domain/shared/events.go) from
// eventTypePrefix; a hand-written literal there is a second source of truth
// that a rename of the prefix would silently miss.
var domainCloudEventTypeLiteral = []string{`"com.warehouse.`, `"urn:warehouse:`}

// TestDomainEventTypesAreBuiltOnlyByTheHelper refuses a domain event whose
// base is a hand-written literal instead of newBase(...): the literal is a
// second source of truth even when its value is right, and no behavioural
// test can tell.
func TestDomainEventTypesAreBuiltOnlyByTheHelper(t *testing.T) {
	const root = "../domain"
	for _, path := range goFilesUnder(t, root, false) {
		if filepath.Base(path) == "events.go" && filepath.Base(filepath.Dir(path)) == "shared" {
			continue // the one home of the prefix (eventTypePrefix)
		}
		assertNoCloudEventTypeLiteral(t, path)
	}
	if t.Failed() {
		fmt.Fprintln(os.Stderr, "domain event types must come from newBase only")
	}
}

// assertNoCloudEventTypeLiteral fails for every line of code in path (comments
// excluded) that carries the namespace as a literal.
func assertNoCloudEventTypeLiteral(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	line := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line++
		text := codeWithoutComment(sc.Text())
		for _, lit := range domainCloudEventTypeLiteral {
			if strings.Contains(text, lit) {
				t.Errorf("%s:%d: CloudEvents type/dataschema literal in the domain (%q) — build the base with newBase in internal/domain/shared/events.go",
					path, line, strings.TrimSpace(text))
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
}

// codeWithoutComment returns the line's code: a whole-line comment is empty,
// a trailing comment is cut.
func codeWithoutComment(line string) string {
	if strings.HasPrefix(strings.TrimSpace(line), "//") {
		return ""
	}
	if c := strings.Index(line, "//"); c >= 0 {
		return line[:c]
	}
	return line
}
