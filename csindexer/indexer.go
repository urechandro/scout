// Package csindexer shells out to csharp-callgraph and writes C# symbols and
// edges to the store.
package csindexer

import (
	"encoding/json"
	"fmt"
	"log"
	"os/exec"
	"strings"

	"github.com/urechandro/scout/store"
)

// QueuePrefix marks the synthetic queue symbols csharp-callgraph emits for
// message-queue hops. They have no file, so they are cleared by ID prefix.
const QueuePrefix = "queue:"

// supportedVersion is the csharp-callgraph output format this package reads.
const supportedVersion = 1

// Config controls what gets indexed.
type Config struct {
	// SolutionPath is the .sln, .slnx or .csproj passed as --solution.
	SolutionPath string
	// Root is the project root passed as --root; only files under it are indexed.
	Root string
	// Command is the binary to run. Default: "csharp-callgraph".
	Command string
	// CommandArgs are extra arguments placed before the generated flags, e.g.
	// ["--property", "EnableWindowsTargeting=true"] or a dll path for
	// Command="dotnet".
	CommandArgs []string
}

// Indexer runs csharp-callgraph and writes its output to a Store.
type Indexer struct {
	cfg   Config
	store *store.Store
}

type Output struct {
	Version     int          `json:"version"`
	Symbols     []csSymbol   `json:"symbols"`
	Edges       []csEdge     `json:"edges"`
	Diagnostics []diagnostic `json:"diagnostics"`
}

type csSymbol struct {
	ID        string `json:"id"`
	Package   string `json:"package"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Signature string `json:"signature"`
	Docstring string `json:"docstring"`
	File      string `json:"file"`
	LineStart int    `json:"line_start"`
	LineEnd   int    `json:"line_end"`
	Body      string `json:"body"`
}

type csEdge struct {
	FromID string `json:"from_id"`
	ToID   string `json:"to_id"`
	Kind   string `json:"kind"`
}

type diagnostic struct {
	Level   string `json:"level"`
	Project string `json:"project"`
	Message string `json:"message"`
}

// New creates an Indexer for the given config and store.
func New(cfg Config, s *store.Store) *Indexer {
	if cfg.Command == "" {
		cfg.Command = "csharp-callgraph"
	}
	return &Indexer{cfg: cfg, store: s}
}

// Run executes a full C# index. Every existing C# symbol and queue symbol is
// replaced, because edges are upserted with ON CONFLICT DO NOTHING: keeping
// old rows would leave edges that no longer exist in the code.
func (idx *Indexer) Run() error {
	out, err := idx.exec()
	if err != nil {
		return err
	}
	return idx.Apply(out)
}

// RunFiles re-runs the full analysis: Roslyn needs the whole solution to
// resolve types, so there is no cheaper per-file path.
func (idx *Indexer) RunFiles(files []string) error {
	return idx.Run()
}

// Apply replaces the store's C# content with out. Exported for tests that
// feed fixture output without running the tool.
func (idx *Indexer) Apply(out *Output) error {
	if out.Version != supportedVersion {
		return fmt.Errorf("csharp-callgraph output version %d not supported (want %d)", out.Version, supportedVersion)
	}
	if err := idx.clear(); err != nil {
		return err
	}
	for _, d := range out.Diagnostics {
		if d.Level == "warning" {
			log.Printf("cs indexer: %s %s", d.Project, d.Message)
		}
	}
	return idx.upsert(out)
}

// Parse decodes csharp-callgraph JSON.
func Parse(raw []byte) (*Output, error) {
	var out Output
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse csharp-callgraph output: %w", err)
	}
	return &out, nil
}

func (idx *Indexer) exec() (*Output, error) {
	args := append([]string{}, idx.cfg.CommandArgs...)
	args = append(args, "--solution", idx.cfg.SolutionPath)
	if idx.cfg.Root != "" {
		args = append(args, "--root", idx.cfg.Root)
	}

	cmd := exec.Command(idx.cfg.Command, args...)
	raw, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("csharp-callgraph failed: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("csharp-callgraph exec: %w", err)
	}
	return Parse(raw)
}

func (idx *Indexer) clear() error {
	files, err := idx.store.GetFilesByExtensions([]string{".cs"})
	if err != nil {
		return fmt.Errorf("list C# files: %w", err)
	}
	for _, f := range files {
		if err := idx.store.DeleteByFile(f); err != nil {
			return fmt.Errorf("delete %s: %w", f, err)
		}
	}
	if err := idx.store.DeleteByIDPrefix(QueuePrefix); err != nil {
		return fmt.Errorf("delete queues: %w", err)
	}
	return nil
}

func (idx *Indexer) upsert(out *Output) error {
	for _, sym := range out.Symbols {
		s := store.Symbol{
			ID:        sym.ID,
			Package:   sym.Package,
			Name:      sym.Name,
			Kind:      sym.Kind,
			Signature: sym.Signature,
			Docstring: sym.Docstring,
			File:      sym.File,
			LineStart: sym.LineStart,
			LineEnd:   sym.LineEnd,
			Body:      sym.Body,
		}
		if err := idx.store.UpsertSymbol(s); err != nil {
			return fmt.Errorf("upsert symbol %s: %w", sym.ID, err)
		}
	}

	for _, edge := range out.Edges {
		e := store.Edge{FromID: edge.FromID, ToID: edge.ToID, Kind: edge.Kind}
		if err := idx.store.UpsertEdge(e); err != nil {
			return fmt.Errorf("upsert edge %s->%s: %w", edge.FromID, edge.ToID, err)
		}
	}

	log.Printf("cs indexer: indexed %d symbols and %d edges", len(out.Symbols), len(out.Edges))
	return nil
}
