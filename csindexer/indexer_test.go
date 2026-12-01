package csindexer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urechandro/scout/store"
)

const fixtureV1 = `{
  "version": 1,
  "tool": "csharp-callgraph",
  "symbols": [
    {"id": "Shop.OrderService.Complete", "package": "Shop", "name": "Complete", "kind": "method",
     "signature": "public Task Complete(int id)", "docstring": "Completes an order.",
     "file": "/repo/Shop/OrderService.cs", "line_start": 10, "line_end": 14, "body": "/* OrderService.cs:10-14 */",
     "project": "Shop", "generated": false, "test": false},
    {"id": "Shop.OrderCompleted", "package": "Shop", "name": "OrderCompleted", "kind": "record",
     "signature": "public record OrderCompleted(int Id)", "file": "/repo/Shop/Messages.cs", "line_start": 3, "line_end": 3},
    {"id": "queue:OrderQueueName", "package": "queues", "name": "OrderQueueName", "kind": "queue",
     "signature": "queue OrderQueueName", "file": "", "line_start": 0, "line_end": 0}
  ],
  "edges": [
    {"from_id": "Shop.OrderService.Complete", "to_id": "Shop.OrderCompleted", "kind": "publishes"},
    {"from_id": "Shop.OrderService.Complete", "to_id": "queue:OrderQueueName", "kind": "sends_to"}
  ],
  "diagnostics": [{"level": "info", "message": "ignored"}]
}`

// Second run: Complete no longer publishes, and the queue is gone.
const fixtureV1Updated = `{
  "version": 1,
  "symbols": [
    {"id": "Shop.OrderService.Complete", "package": "Shop", "name": "Complete", "kind": "method",
     "signature": "public Task Complete(int id)", "file": "/repo/Shop/OrderService.cs", "line_start": 10, "line_end": 12}
  ],
  "edges": []
}`

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.New(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func apply(t *testing.T, idx *Indexer, raw string) {
	t.Helper()
	out, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := idx.Apply(out); err != nil {
		t.Fatalf("apply: %v", err)
	}
}

func TestApply_WritesSymbolsAndEdges(t *testing.T) {
	s := newStore(t)
	apply(t, New(Config{}, s), fixtureV1)

	sym, err := s.GetSymbol("Shop.OrderService.Complete")
	if err != nil {
		t.Fatalf("get symbol: %v", err)
	}
	if sym.Docstring != "Completes an order." || sym.LineEnd != 14 || sym.Body != "/* OrderService.cs:10-14 */" {
		t.Errorf("unexpected symbol: %+v", sym)
	}
	if _, err := s.GetSymbol("queue:OrderQueueName"); err != nil {
		t.Errorf("queue symbol missing: %v", err)
	}

	queues, err := s.GetByKind("queue")
	if err != nil || len(queues) != 1 {
		t.Fatalf("queues = %v, err %v", queues, err)
	}
}

func TestApply_ReplacesPreviousRunIncludingEdgesAndQueues(t *testing.T) {
	s := newStore(t)
	idx := New(Config{}, s)
	apply(t, idx, fixtureV1)
	apply(t, idx, fixtureV1Updated)

	if _, err := s.GetSymbol("Shop.OrderCompleted"); err == nil {
		t.Error("removed record still present")
	}
	if _, err := s.GetSymbol("queue:OrderQueueName"); err == nil {
		t.Error("removed queue still present")
	}
	sym, err := s.GetSymbol("Shop.OrderService.Complete")
	if err != nil || sym.LineEnd != 12 {
		t.Errorf("updated symbol = %+v, err %v", sym, err)
	}
}

func TestApply_LeavesOtherLanguagesAlone(t *testing.T) {
	s := newStore(t)
	goSym := store.Symbol{ID: "example.com/app.Run", Name: "Run", Kind: "func", Signature: "func Run()", File: "/repo/app/run.go"}
	if err := s.UpsertSymbol(goSym); err != nil {
		t.Fatal(err)
	}

	apply(t, New(Config{}, s), fixtureV1)

	if _, err := s.GetSymbol(goSym.ID); err != nil {
		t.Errorf("go symbol deleted: %v", err)
	}
}

func TestApply_RejectsUnknownVersion(t *testing.T) {
	out, err := Parse([]byte(`{"version": 2, "symbols": [], "edges": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := New(Config{}, newStore(t)).Apply(out); err == nil || !strings.Contains(err.Error(), "version 2") {
		t.Errorf("err = %v, want version error", err)
	}
}

// fakeTool writes a script that records its arguments and prints the fixture.
func fakeTool(t *testing.T, fixture string, exitCode int) (command string, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	fixturePath := filepath.Join(dir, "out.json")
	if err := os.WriteFile(fixturePath, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	argsFile = filepath.Join(dir, "args")
	script := filepath.Join(dir, "csharp-callgraph")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\n"
	if exitCode != 0 {
		body += "echo 'boom: bad solution' >&2\nexit " + string(rune('0'+exitCode)) + "\n"
	} else {
		body += "cat " + fixturePath + "\n"
	}
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script, argsFile
}

func TestRun_PassesFlagsAndIndexesOutput(t *testing.T) {
	command, argsFile := fakeTool(t, fixtureV1, 0)
	s := newStore(t)
	idx := New(Config{
		SolutionPath: "/repo/Shop.sln",
		Root:         "/repo",
		Command:      command,
		CommandArgs:  []string{"--property", "EnableWindowsTargeting=true"},
	}, s)

	if err := idx.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}

	args, _ := os.ReadFile(argsFile)
	want := "--property\nEnableWindowsTargeting=true\n--solution\n/repo/Shop.sln\n--root\n/repo\n"
	if string(args) != want {
		t.Errorf("args = %q, want %q", args, want)
	}
	if _, err := s.GetSymbol("Shop.OrderService.Complete"); err != nil {
		t.Errorf("symbol missing after run: %v", err)
	}
}

func TestRun_ReportsToolStderrOnFailure(t *testing.T) {
	command, _ := fakeTool(t, "", 1)
	err := New(Config{SolutionPath: "x.sln", Command: command}, newStore(t)).Run()
	if err == nil || !strings.Contains(err.Error(), "boom: bad solution") {
		t.Errorf("err = %v, want tool stderr", err)
	}
}
