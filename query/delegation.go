package query

import (
	"sort"
	"strings"

	"github.com/urechandro/scout/store"
)

const (
	// delegationOrigins caps how many top-ranked results are followed, so a
	// discovery query costs a bounded number of edge lookups.
	delegationOrigins = 10
	delegationDepth   = 5
	// delegationLift places the end of a chain just above its origin.
	delegationLift = 0.1
)

// followDelegation lifts the symbols that hold the logic above the thin
// layers that reach them. A query for "print price labels" matches every
// layer by name: the frontend API helper, the generated HTTP client, the
// controller action and the provider interface member. Each only passes the
// call on under the same name, and the implementation ends up ranked last or
// trimmed. From each top result this follows same-name calls and interface
// implementations down, and scores where the chain ends just above where it
// started. Intermediate layers keep their own scores and are not added.
func (e *Engine) followDelegation(scored map[string]*SymbolSummary) {
	type origin struct {
		id    string
		score float64
	}
	var origins []origin
	for id, s := range scored {
		if s.Kind == "method" || s.Kind == "func" {
			origins = append(origins, origin{id, s.Score})
		}
	}
	sort.Slice(origins, func(i, j int) bool {
		if origins[i].score != origins[j].score {
			return origins[i].score > origins[j].score
		}
		return origins[i].id < origins[j].id
	})
	if len(origins) > delegationOrigins {
		origins = origins[:delegationOrigins]
	}

	for _, o := range origins {
		for _, end := range e.delegationTargets(o.id) {
			if isCSTestFile(end.File) {
				continue
			}
			lifted := o.score + delegationLift
			if existing := scored[end.ID]; existing != nil {
				if existing.Score < lifted {
					existing.Score = lifted
				}
				continue
			}
			end.Score = lifted
			end.Why = "delegated to from " + o.id
			scored[end.ID] = &end
		}
	}
}

// delegationTargets returns where a chain of same-name delegation starting at
// id ends: the implementations of an interface member, or the last method in
// a run of single same-name callees. Several implementations are all returned
// and end the chain; so does a symbol with several same-name callees.
func (e *Engine) delegationTargets(id string) []SymbolSummary {
	visited := map[string]bool{id: true}
	current := id
	for depth := 0; depth < delegationDepth; depth++ {
		sym, err := e.store.GetSymbol(current)
		if err != nil || sym == nil {
			return nil
		}
		name := delegationName(sym.Name)

		if impls, err := e.store.GetImplementors(current); err == nil && len(impls) > 0 {
			var out []SymbolSummary
			for _, impl := range impls {
				if !visited[impl.ID] && delegationName(impl.Name) == name {
					out = append(out, toSummary(impl, 0, ""))
				}
			}
			if len(out) == 1 {
				// One implementation may delegate further.
				visited[out[0].ID] = true
				current = out[0].ID
				continue
			}
			return out
		}

		callees, err := e.store.GetCallees(current)
		if err != nil {
			return nil
		}
		next := ""
		for _, c := range callees {
			if visited[c.ID] || !delegatesTo(name, c) {
				continue
			}
			if next != "" {
				next = ""
				break
			}
			next = c.ID
		}
		if next == "" {
			break
		}
		visited[next] = true
		current = next
	}
	if current == id {
		return nil
	}
	end, err := e.store.GetSymbol(current)
	if err != nil || end == nil {
		return nil
	}
	return []SymbolSummary{toSummary(*end, 0, "")}
}

// delegatesTo reports whether callee continues the operation named name
// (normalized by delegationName). Besides an equal name, the callee may carry
// part of the name in its type: a controller's BookWeaponFreightAsync calling
// IWeaponFreightProvider.BookAsync.
func delegatesTo(name string, callee store.Symbol) bool {
	calleeName := delegationName(callee.Name)
	if calleeName == name {
		return true
	}
	stem := ownerStem(callee)
	if stem == "" {
		return false
	}
	if calleeName+stem == name {
		return true
	}
	// GetByEmailAsync on BackInStockSubscriptionService: get+stem+byemail.
	words := strings.Fields(decomposeIdentifier(strings.TrimSuffix(callee.Name, "Async")))
	return len(words) > 1 && words[0]+stem+strings.Join(words[1:], "") == name
}

// ownerStem returns the lowercased name of the type declaring sym, without an
// interface "I" prefix or a role suffix: IWeaponFreightProvider.BookAsync ->
// "weaponfreight". Empty when sym's ID has no owner type.
func ownerStem(sym store.Symbol) string {
	i := strings.LastIndex(sym.ID, "."+sym.Name)
	if i < 0 {
		return ""
	}
	owner := sym.ID[:i]
	owner = owner[strings.LastIndex(owner, ".")+1:]
	if len(owner) > 2 && owner[0] == 'I' && owner[1] >= 'A' && owner[1] <= 'Z' {
		owner = owner[1:]
	}
	for _, suffix := range []string{"Provider", "Service", "Repository", "Handler", "Client", "Manager"} {
		if trimmed, ok := strings.CutSuffix(owner, suffix); ok && trimmed != "" {
			owner = trimmed
			break
		}
	}
	return strings.ToLower(owner)
}

// delegationName compares names across layers: PrintPriceLabelsAsync (C#)
// and printPriceLabels (TypeScript) are the same operation.
func delegationName(name string) string {
	return strings.TrimSuffix(strings.ToLower(name), "async")
}
