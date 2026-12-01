package query

import (
	"testing"

	"github.com/urechandro/scout/store"
)

// seedDelegationChain mirrors an NSwag-linked stack where every layer is
// named after the operation and only the provider holds the logic:
//
//	api.printPriceLabels -> ProductClient.printPriceLabels -> ProductController.PrintPriceLabelsAsync
//	  -> IProductProvider.PrintPriceLabelsAsync <-implements- OmniumProductProvider.PrintPriceLabelsAsync
func seedDelegationChain(t *testing.T, s *store.Store) {
	t.Helper()
	const (
		api        = "admin/src/lib/api.printPriceLabels"
		client     = "admin/src/client/apiClient.ProductClient.printPriceLabels"
		controller = "Api.Controllers.ProductController.PrintPriceLabelsAsync"
		iface      = "Api.Providers.IProductProvider.PrintPriceLabelsAsync"
		impl       = "Api.Omnium.OmniumProductProvider.PrintPriceLabelsAsync"
	)
	seedSymbols(t, s, []store.Symbol{
		{ID: api, Name: "printPriceLabels", Kind: "func", Signature: "function printPriceLabels(request: PrintPriceLabelsRequest)", File: "/repo/admin/src/lib/api.ts"},
		{ID: client, Name: "printPriceLabels", Kind: "method", Signature: "printPriceLabels(body: PrintPriceLabelsRequest): Promise<void>", File: "/repo/admin/src/client/apiClient.ts"},
		{ID: controller, Name: "PrintPriceLabelsAsync", Kind: "method", Signature: `[HttpPost("print-price-labels")] public Task<IActionResult> PrintPriceLabelsAsync(PrintPriceLabelsRequest request)`, File: "/repo/Api/Controllers/ProductController.cs"},
		{ID: iface, Name: "PrintPriceLabelsAsync", Kind: "method", Signature: "Task PrintPriceLabelsAsync(PrintPriceLabelsRequest request)", File: "/repo/Api/Providers/IProductProvider.cs"},
		{ID: impl, Name: "PrintPriceLabelsAsync", Kind: "method", Signature: "public Task PrintPriceLabelsAsync(PrintPriceLabelsRequest request)", File: "/repo/Api/Omnium/OmniumProductProvider.cs"},
		{ID: "Api.Tests.PriceLabelTests.Printed_price_labels_are_recorded", Name: "Printed_price_labels_are_recorded", Kind: "method", Signature: "public void Printed_price_labels_are_recorded()", File: "/repo/Api.Tests/PriceLabelTests.cs"},
	})
	for _, e := range []store.Edge{
		{FromID: api, ToID: client, Kind: "calls"},
		{FromID: client, ToID: controller, Kind: "calls"},
		{FromID: controller, ToID: iface, Kind: "calls"},
		{FromID: impl, ToID: iface, Kind: "implements"},
	} {
		if err := s.UpsertEdge(e); err != nil {
			t.Fatal(err)
		}
	}
}

func rankOf(resp *ContextResponse, id string) int {
	for i, s := range resp.Symbols {
		if s.ID == id {
			return i + 1
		}
	}
	return 0
}

func TestGetRelevantContext_ImplementationOutranksDelegatingLayers(t *testing.T) {
	s := newTestStore(t)
	seedDelegationChain(t, s)
	engine := New(s, Options{})

	resp, err := engine.GetRelevantContext(ContextRequest{Task: "print price labels"})
	if err != nil {
		t.Fatal(err)
	}
	if got := rankOf(resp, "Api.Omnium.OmniumProductProvider.PrintPriceLabelsAsync"); got != 1 {
		t.Errorf("implementation rank = %d, want 1; results: %v", got, ids(resp.Symbols))
	}
	test := rankOf(resp, "Api.Tests.PriceLabelTests.Printed_price_labels_are_recorded")
	iface := rankOf(resp, "Api.Providers.IProductProvider.PrintPriceLabelsAsync")
	if test != 0 && test < iface {
		t.Errorf("test method rank %d above interface rank %d", test, iface)
	}
}

func TestTestPenalty(t *testing.T) {
	cases := map[string]bool{
		"/repo/Api.Tests/PriceLabelTests.cs": true,
		"/repo/tests/Api/PriceLabelTests.cs": true,
		"/repo/Api/PriceLabelService.cs":     false,
		"/repo/admin/src/lib/api.test.ts":    false,
	}
	for file, want := range cases {
		if got := testPenalty(store.Symbol{File: file}) < 0; got != want {
			t.Errorf("testPenalty(%q) negative = %v, want %v", file, got, want)
		}
	}
}

func TestDelegationTargets(t *testing.T) {
	s := newTestStore(t)
	seedDelegationChain(t, s)
	seedSymbols(t, s, []store.Symbol{
		{ID: "Api.Controllers.FreightController.BookWeaponFreightAsync", Name: "BookWeaponFreightAsync", Kind: "method", File: "/repo/Api/Controllers/FreightController.cs"},
		{ID: "Api.Providers.IWeaponFreightProvider.BookAsync", Name: "BookAsync", Kind: "method", File: "/repo/Api/Providers/IWeaponFreightProvider.cs"},
		{ID: "Api.Omnium.OmniumWeaponFreightProvider.BookAsync", Name: "BookAsync", Kind: "method", File: "/repo/Api/Omnium/OmniumWeaponFreightProvider.cs"},
		{ID: "Api.Fortnox.FortnoxWeaponFreightProvider.BookAsync", Name: "BookAsync", Kind: "method", File: "/repo/Api/Fortnox/FortnoxWeaponFreightProvider.cs"},
		{ID: "Api.Controllers.FreightController.Log", Name: "Log", Kind: "method", File: "/repo/Api/Controllers/FreightController.cs"},
	})
	for _, e := range []store.Edge{
		{FromID: "Api.Controllers.FreightController.BookWeaponFreightAsync", ToID: "Api.Controllers.FreightController.Log", Kind: "calls"},
		{FromID: "Api.Controllers.FreightController.BookWeaponFreightAsync", ToID: "Api.Providers.IWeaponFreightProvider.BookAsync", Kind: "calls"},
		{FromID: "Api.Omnium.OmniumWeaponFreightProvider.BookAsync", ToID: "Api.Providers.IWeaponFreightProvider.BookAsync", Kind: "implements"},
		{FromID: "Api.Fortnox.FortnoxWeaponFreightProvider.BookAsync", ToID: "Api.Providers.IWeaponFreightProvider.BookAsync", Kind: "implements"},
	} {
		if err := s.UpsertEdge(e); err != nil {
			t.Fatal(err)
		}
	}
	engine := New(s, Options{})

	cases := map[string][]string{
		// TS helper -> client -> controller -> interface -> one implementation.
		"admin/src/lib/api.printPriceLabels": {"Api.Omnium.OmniumProductProvider.PrintPriceLabelsAsync"},
		// The provider type carries "WeaponFreight"; two implementations end the chain.
		"Api.Controllers.FreightController.BookWeaponFreightAsync": {
			"Api.Fortnox.FortnoxWeaponFreightProvider.BookAsync",
			"Api.Omnium.OmniumWeaponFreightProvider.BookAsync",
		},
		// Already the end of its chain.
		"Api.Omnium.OmniumProductProvider.PrintPriceLabelsAsync": nil,
	}
	for origin, want := range cases {
		got := map[string]bool{}
		for _, s := range engine.delegationTargets(origin) {
			got[s.ID] = true
		}
		if len(got) != len(want) {
			t.Errorf("delegationTargets(%s) = %v, want %v", origin, got, want)
			continue
		}
		for _, id := range want {
			if !got[id] {
				t.Errorf("delegationTargets(%s) = %v, want %v", origin, got, want)
			}
		}
	}
}

func TestDelegatesTo(t *testing.T) {
	cases := []struct {
		name   string
		callee store.Symbol
		want   bool
	}{
		{"printpricelabels", store.Symbol{ID: "A.IProductProvider.PrintPriceLabelsAsync", Name: "PrintPriceLabelsAsync"}, true},
		{"bookweaponfreight", store.Symbol{ID: "A.IWeaponFreightProvider.BookAsync", Name: "BookAsync"}, true},
		{"getbackinstockbyemail", store.Symbol{ID: "A.BackInStockService.GetByEmailAsync", Name: "GetByEmailAsync"}, true},
		{"bookweaponfreight", store.Symbol{ID: "A.IParcelProvider.BookAsync", Name: "BookAsync"}, false},
		{"printpricelabels", store.Symbol{ID: "A.Logger.Log", Name: "Log"}, false},
	}
	for _, c := range cases {
		if got := delegatesTo(c.name, c.callee); got != c.want {
			t.Errorf("delegatesTo(%q, %s) = %v, want %v", c.name, c.callee.ID, got, c.want)
		}
	}
}
