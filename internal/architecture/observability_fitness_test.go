package architecture

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Observability standard v2 (ADR-0055): every binary sets up telemetry, logs
// through the trace-correlating logger, and every pgxpool is traced.

var bareHandler = regexp.MustCompile(`slog\.New(JSON|Text)Handler\(`)

func untracedPool(src string) bool {
	if strings.Contains(src, "pgxpool.New(") {
		return true
	}
	return strings.Contains(src, "pgxpool.NewWithConfig(") && !strings.Contains(src, "otelpgx.NewTracer(")
}

func TestEveryBinarySetsUpTelemetry(t *testing.T) {
	cmds, err := os.ReadDir("../../cmd")
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range cmds {
		files, _ := filepath.Glob("../../cmd/" + cmd.Name() + "/*.go")
		var src strings.Builder
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			src.Write(b)
		}
		for _, call := range []string{"telemetry.Setup(", "telemetry.NewLogger("} {
			if !strings.Contains(src.String(), call) {
				t.Errorf("cmd/%s: WHAT: no %s). WHY: the binary's traces or logs are lost. FIX: call it at boot (ADR-0055)", cmd.Name(), call)
			}
		}
	}
}

func TestLoggersCarryTraceContextAndPoolsAreTraced(t *testing.T) {
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bareHandler.Match(b) && !strings.HasSuffix(path, "telemetry/slogotel.go") {
				t.Errorf("%s: WHAT: a slog handler outside telemetry. WHY: its lines carry no trace ids. FIX: use telemetry.NewLogger", path)
			}
			if untracedPool(string(b)) {
				t.Errorf("%s: WHAT: pgxpool without a tracer. WHY: queries are invisible in traces. FIX: set ConnConfig.Tracer = otelpgx.NewTracer() and use pgxpool.NewWithConfig", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestObservabilityDetectorsFailOnBadFixtures(t *testing.T) {
	if !bareHandler.MatchString(`slog.New(slog.NewJSONHandler(os.Stdout, nil))`) {
		t.Error("a bare handler passed")
	}
	if !untracedPool(`pgxpool.NewWithConfig(ctx, cfg)`) || !untracedPool(`pgxpool.New(ctx, url)`) {
		t.Error("an untraced pool passed")
	}
}
