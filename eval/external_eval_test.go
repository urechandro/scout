package eval

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/urechandro/scout/query"
	"github.com/urechandro/scout/store"
)

// TestExternalFixtures measures get_relevant_context ranking on an index of
// a codebase that cannot be committed here (a private C# solution, say).
// Fixtures and the database stay outside the repo:
//
//	SCOUT_EVAL_DB=/path/to/index.db \
//	SCOUT_EVAL_FIXTURES=/path/to/fixtures.yaml \
//	  go test ./eval -run TestExternalFixtures -v
//
// It reports the rank of each fixture's best must_include/should_include
// target plus recall@5/@10 and MRR, and fails only on max_rank violations.
// The database is copied first: opening it migrates the schema.
func TestExternalFixtures(t *testing.T) {
	dbPath := os.Getenv("SCOUT_EVAL_DB")
	fixturesPath := os.Getenv("SCOUT_EVAL_FIXTURES")
	if dbPath == "" || fixturesPath == "" {
		t.Skip("SCOUT_EVAL_DB and SCOUT_EVAL_FIXTURES not set")
	}

	s, err := store.New(copyFile(t, dbPath))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	eng := query.New(s, query.Options{})

	fixtures, err := LoadFixtures(fixturesPath)
	if err != nil {
		t.Fatal(err)
	}

	var metrics retrievalMetrics
	var summary []string
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) {
			started := time.Now()
			result, err := RunFixture(eng, f)
			if err != nil {
				t.Fatalf("%s: %v", f.Tool, err)
			}
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			metrics.record(result, len(data), time.Since(started))
			metrics.recordRanking(f, result)

			rank := bestTargetRank(f, result)
			summary = append(summary, formatRank(f.Name, rank))
			if resp, ok := result.(*query.ContextResponse); ok {
				for i, sym := range resp.Symbols {
					if i == 5 {
						break
					}
					t.Logf("  %d. %s %s", i+1, sym.Kind, sym.ID)
				}
				for target, maxRank := range f.MaxRank {
					if r := symbolRank(resp, target); r == 0 || r > maxRank {
						t.Errorf("max_rank %q: got rank %d, want 1..%d", target, r, maxRank)
					}
				}
			}
		})
	}
	t.Logf("best target rank per fixture (0 = not returned):\n%s", strings.Join(summary, "\n"))
	metrics.log(t, "external")
}

func formatRank(name string, rank int) string {
	if rank == 0 {
		return fmt.Sprintf("   -  %s", name)
	}
	return fmt.Sprintf("  %2d  %s", rank, name)
}

func copyFile(t *testing.T, src string) string {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return dst
}
