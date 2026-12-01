package indexer

import (
	"testing"

	"github.com/urechandro/scout/store"
)

const clientFile = "/repo/admin/src/backend-client/auto-generated/apiClient.ts"

func seedNSwagCorpus(t *testing.T) *store.Store {
	t.Helper()
	s := newLinkStore(t)

	syms := []store.Symbol{
		// C# controller actions
		{ID: "Api.Controllers.ProductController.PrintPriceLabelsAsync", Name: "PrintPriceLabelsAsync", Kind: "method", File: "/repo/Api/Controllers/ProductController.cs"},
		{ID: "Api.Controllers.ProductController.GetStock", Name: "GetStock", Kind: "method", File: "/repo/Api/Controllers/ProductController.cs"},
		{ID: "Api.Controllers.CartController.Get(int)", Name: "Get", Kind: "method", File: "/repo/Api/Controllers/CartController.cs"},
		{ID: "Api.Controllers.CartController.Get(string)", Name: "Get", Kind: "method", File: "/repo/Api/Controllers/CartController.cs"},
		{ID: "Api.Services.ProductService.PrintPriceLabelsAsync", Name: "PrintPriceLabelsAsync", Kind: "method", File: "/repo/Api/Services/ProductService.cs"},
		// Generated TS client
		{ID: "admin/src/backend-client/auto-generated/apiClient.ProductClient.printPriceLabels", Name: "printPriceLabels", Kind: "method", File: clientFile},
		{ID: "admin/src/backend-client/auto-generated/apiClient.ProductClient.processPrintPriceLabels", Name: "processPrintPriceLabels", Kind: "method", File: clientFile},
		{ID: "admin/src/backend-client/auto-generated/apiClient.ProductClient.getStock", Name: "getStock", Kind: "method", File: clientFile},
		{ID: "admin/src/backend-client/auto-generated/apiClient.CartClient.get", Name: "get", Kind: "method", File: clientFile},
		// Hand-written TS class that is not a client
		{ID: "admin/src/lib/printing.ProductPrinter.printPriceLabels", Name: "printPriceLabels", Kind: "method", File: "/repo/admin/src/lib/printing.ts"},
	}
	for i := range syms {
		syms[i].Signature = syms[i].Name
	}
	seed(t, s, syms...)
	return s
}

func callersOf(t *testing.T, s *store.Store, id string) map[string]bool {
	t.Helper()
	callers, err := s.GetCallers(id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, c := range callers {
		out[c.ID] = true
	}
	return out
}

func TestLinkNSwagClients_LinksClientMethodsToActions(t *testing.T) {
	s := seedNSwagCorpus(t)

	linked, err := LinkNSwagClients(s)
	if err != nil {
		t.Fatal(err)
	}
	if linked != 2 {
		t.Errorf("linked = %d, want 2 (printPriceLabels, getStock)", linked)
	}

	got := callersOf(t, s, "Api.Controllers.ProductController.PrintPriceLabelsAsync")
	if !got["admin/src/backend-client/auto-generated/apiClient.ProductClient.printPriceLabels"] || len(got) != 1 {
		t.Errorf("callers of PrintPriceLabelsAsync = %v", got)
	}
	if got := callersOf(t, s, "Api.Controllers.ProductController.GetStock"); len(got) != 1 {
		t.Errorf("callers of GetStock = %v", got)
	}
	// Only controllers are HTTP endpoints.
	if got := callersOf(t, s, "Api.Services.ProductService.PrintPriceLabelsAsync"); len(got) != 0 {
		t.Errorf("service linked: %v", got)
	}
}

func TestLinkNSwagClients_SkipsOverloadedActions(t *testing.T) {
	s := seedNSwagCorpus(t)
	if _, err := LinkNSwagClients(s); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"Api.Controllers.CartController.Get(int)", "Api.Controllers.CartController.Get(string)"} {
		if got := callersOf(t, s, id); len(got) != 0 {
			t.Errorf("ambiguous action %s linked: %v", id, got)
		}
	}
}

func TestLinkNSwagClients_RebuildsInsteadOfAccumulating(t *testing.T) {
	s := seedNSwagCorpus(t)
	if _, err := LinkNSwagClients(s); err != nil {
		t.Fatal(err)
	}

	// The action is renamed: its old link must disappear on relink.
	if err := s.DeleteByFile("/repo/Api/Controllers/ProductController.cs"); err != nil {
		t.Fatal(err)
	}
	renamed := store.Symbol{ID: "Api.Controllers.ProductController.PrintLabelsAsync", Name: "PrintLabelsAsync", Kind: "method", Signature: "x", File: "/repo/Api/Controllers/ProductController.cs"}
	seed(t, s, renamed)
	// A stale TS->C# edge whose endpoints both still exist.
	if err := s.UpsertEdge(store.Edge{
		FromID: "admin/src/backend-client/auto-generated/apiClient.ProductClient.getStock",
		ToID:   renamed.ID, Kind: "calls",
	}); err != nil {
		t.Fatal(err)
	}

	linked, err := LinkNSwagClients(s)
	if err != nil {
		t.Fatal(err)
	}
	if linked != 0 {
		t.Errorf("linked = %d, want 0", linked)
	}
	if got := callersOf(t, s, renamed.ID); len(got) != 0 {
		t.Errorf("stale link survived: %v", got)
	}
}

func TestOwnerName(t *testing.T) {
	cases := map[string]store.Symbol{
		"ProductController": {ID: "Api.Controllers.ProductController.Get(int,string)", Name: "Get"},
		"ProductClient":     {ID: "admin/src/api.v2/apiClient.ProductClient.get", Name: "get"},
		"":                  {ID: "weird", Name: "get"},
	}
	for want, sym := range cases {
		if got := ownerName(sym); got != want {
			t.Errorf("ownerName(%q) = %q, want %q", sym.ID, got, want)
		}
	}
}
