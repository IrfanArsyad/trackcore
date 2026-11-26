package app

import (
	"encoding/csv"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestTraceabilityEvidenceExists enforces docs/02-SRS.md: every planning
// task (planning/tasks.csv, 241 rows) maps to evidence, and every referenced
// test function or file actually exists in the repository — evidence cannot
// be invented. PENDING-* markers are allowed only for items whose evidence is
// produced outside unit tests and are reported by the release gate.
func TestTraceabilityEvidenceExists(t *testing.T) {
	_, self, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(self), "..", "..")
	rows := readCSV(t, filepath.Join(root, "docs", "traceability.csv"))
	planned := readCSV(t, filepath.Join(root, "parity", "feature-matrix.csv"))
	want := map[string]bool{}
	for _, r := range planned[1:] {
		want[strings.TrimPrefix(r[0], "\xef\xbb\xbf")] = true
	}
	// index every Go test/fuzz function
	funcs := map[string]bool{}
	re := regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)[A-Za-z0-9_]+)\(`)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == "dist") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(p, "_test.go") {
			b, _ := os.ReadFile(p)
			for _, m := range re.FindAllSubmatch(b, -1) {
				funcs[string(m[1])] = true
			}
		}
		return nil
	})
	seen := map[string]bool{}
	pending := 0
	for _, r := range rows[1:] {
		id := r[0]
		seen[id] = true
		if !want[id] {
			t.Errorf("%s is not a planned task", id)
		}
		for _, ev := range strings.Split(r[1], ";") {
			ev = strings.TrimSpace(ev)
			switch {
			case ev == "":
				t.Errorf("%s: empty evidence", id)
			case strings.HasPrefix(ev, "PENDING-"):
				pending++
			case strings.HasPrefix(ev, "Test") || strings.HasPrefix(ev, "Fuzz"):
				if !funcs[ev] {
					t.Errorf("%s: test %s does not exist", id, ev)
				}
			default:
				if _, err := os.Stat(filepath.Join(root, ev)); err != nil {
					t.Errorf("%s: evidence path %s does not exist", id, ev)
				}
			}
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("%s has no traceability row", id)
		}
	}
	t.Logf("tasks=%d pending-evidence-markers=%d indexed-tests=%d", len(want), pending, len(funcs))
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
