package indexer

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/urechandro/scout/csindexer"
	"github.com/urechandro/scout/store"
)

func TestIsCSSource(t *testing.T) {
	cases := map[string]bool{
		"/repo/App/OrderService.cs":                       true,
		"/repo/App/Form.Designer.cs":                      true,
		"/repo/App/obj/Debug/net10.0/App.AssemblyInfo.cs": false,
		"/repo/App/bin/Release/Gen.cs":                    false,
		"/repo/App/notes.csv":                             false,
		"/repo/App/App.csproj":                            false,
	}
	for path, want := range cases {
		if got := isCSSource(path); got != want {
			t.Errorf("isCSSource(%q) = %v, want %v", path, got, want)
		}
	}
}

// A burst of saves produces one debounced reindex whose output lands in the store.
func TestWatcher_CSChangesTriggerOneDebouncedReindex(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "runs")
	fixture := filepath.Join(dir, "out.json")
	if err := os.WriteFile(fixture, []byte(`{"version":1,"symbols":[{"id":"App.Run","package":"App","name":"Run","kind":"method","signature":"void Run()","file":"/repo/App/Run.cs","line_start":1,"line_end":1}],"edges":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(dir, "csharp-callgraph")
	script := "#!/bin/sh\necho run >> " + counter + "\ncat " + fixture + "\n"
	if err := os.WriteFile(tool, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	s, err := store.New(filepath.Join(dir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	reindexed := make(chan string, 4)
	w := NewWatcher(nil, s, WatcherConfig{
		Root:         dir,
		FullDebounce: 50 * time.Millisecond,
		CSIndexer:    csindexer.New(csindexer.Config{SolutionPath: "App.sln", Command: tool}, s),
		PostReindex:  func(kind string, _ []string) { reindexed <- kind },
	})

	for i := 0; i < 3; i++ {
		w.handleCSChange("/repo/App/Run.cs")
	}

	select {
	case kind := <-reindexed:
		if kind != "cs" {
			t.Errorf("post-reindex kind = %q, want cs", kind)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no reindex within 5s")
	}

	if _, err := s.GetSymbol("App.Run"); err != nil {
		t.Errorf("symbol not indexed: %v", err)
	}
	runs, _ := os.ReadFile(counter)
	if string(runs) != "run\n" {
		t.Errorf("tool ran %q, want exactly once", runs)
	}
}

func TestWatcher_CSChangeWithoutIndexerIsIgnored(t *testing.T) {
	w := NewWatcher(nil, nil, WatcherConfig{Root: t.TempDir()})
	w.handleCSChange("/repo/App/Run.cs")
	if w.csTimer != nil {
		t.Error("timer scheduled without a C# indexer")
	}
}
