package indexer

import (
	"fmt"
	"log"
	"strings"

	"github.com/urechandro/scout/store"
)

var (
	tsExtensions = []string{".ts", ".tsx"}
	csExtensions = []string{".cs"}
)

// LinkNSwagClients creates "calls" edges from NSwag-generated TypeScript
// client methods to the ASP.NET controller actions they reach over HTTP, so
// callers of a controller action include the frontend code using it.
//
// NSwag names the client for XController "XClient" and each method after its
// action in camelCase, without an "Async" suffix: ProductClient.printPriceLabels
// calls ProductController.PrintPriceLabelsAsync. The client's processX
// response parsers match no action and are left unlinked. Names that match
// more than one action are skipped. Returns the number of edges linked.
func LinkNSwagClients(s *store.Store) (int, error) {
	// Rebuild, don't accumulate: TS→C# calls edges are only ever created
	// here, so anything not re-added below was stale.
	if err := s.DeleteEdgesBetweenExtensions("calls", tsExtensions, csExtensions); err != nil {
		return 0, fmt.Errorf("clear stale nswag links: %w", err)
	}

	methods, err := s.GetByKind("method")
	if err != nil {
		return 0, fmt.Errorf("get methods: %w", err)
	}

	type key struct{ prefix, name string }
	actions := map[key][]store.Symbol{}
	for _, m := range methods {
		if !hasAnySuffix(m.File, csExtensions) {
			continue
		}
		prefix, ok := strings.CutSuffix(ownerName(m), "Controller")
		if !ok || prefix == "" {
			continue
		}
		name := strings.TrimSuffix(m.Name, "Async")
		k := key{strings.ToLower(prefix), strings.ToLower(name)}
		actions[k] = append(actions[k], m)
	}
	if len(actions) == 0 {
		return 0, nil
	}

	var linked, ambiguous int
	for _, m := range methods {
		if !hasAnySuffix(m.File, tsExtensions) {
			continue
		}
		prefix, ok := strings.CutSuffix(ownerName(m), "Client")
		if !ok || prefix == "" {
			continue
		}
		matches := actions[key{strings.ToLower(prefix), strings.ToLower(m.Name)}]
		if len(matches) > 1 {
			ambiguous++
			continue
		}
		if len(matches) == 0 {
			continue
		}
		if err := s.UpsertEdge(store.Edge{FromID: m.ID, ToID: matches[0].ID, Kind: "calls"}); err != nil {
			log.Printf("link nswag edge from %s to %s failed: %v", m.ID, matches[0].ID, err)
			continue
		}
		linked++
	}
	if ambiguous > 0 {
		log.Printf("nswag linking: skipped %d client methods matching several controller actions (overloads)", ambiguous)
	}
	return linked, nil
}

// ownerName returns the simple name of the type declaring a member, from
// IDs like "Ns.ProductController.Get(int)" or "src/api.ProductClient.get".
func ownerName(sym store.Symbol) string {
	i := strings.LastIndex(sym.ID, "."+sym.Name)
	if i < 0 {
		return ""
	}
	owner := sym.ID[:i]
	return owner[strings.LastIndex(owner, ".")+1:]
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}
