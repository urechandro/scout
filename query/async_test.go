package query

import (
	"testing"

	"github.com/urechandro/scout/store"
)

// seedQueueCorpus mirrors csharp-callgraph output for one message flow:
//
//	OrderService.Complete -publishes-> OrderCompleted <-handles- OrderCompletedHandler.HandleAsync
//	OrderService.Complete -sends_to-> queue:OrderQueue <-triggered_by- OrderFunction.Run
//	Checkout.Pay -calls-> OrderService.Complete
func seedQueueCorpus(t *testing.T, s *store.Store) {
	t.Helper()
	seedSymbols(t, s, []store.Symbol{
		{ID: "Shop.OrderService.Complete", Name: "Complete", Kind: "method", Signature: "public Task Complete(int id)", File: "/repo/Shop/OrderService.cs", LineStart: 5, LineEnd: 9},
		{ID: "Shop.Checkout.Pay", Name: "Pay", Kind: "method", Signature: "public Task Pay()", File: "/repo/Shop/Checkout.cs", LineStart: 3, LineEnd: 6},
		{ID: "Shop.OrderCompleted", Name: "OrderCompleted", Kind: "record", Signature: "public record OrderCompleted(int Id)", File: "/repo/Shop/Messages.cs", LineStart: 1, LineEnd: 1},
		{ID: "Shop.OrderCompletedHandler.HandleAsync", Name: "HandleAsync", Kind: "method", Signature: "public Task HandleAsync(OrderCompleted m)", File: "/repo/Functions/OrderCompletedHandler.cs", LineStart: 4, LineEnd: 8},
		{ID: "Shop.OrderFunction.Run", Name: "Run", Kind: "method", Signature: `public Task Run([ServiceBusTrigger("%OrderQueue%")] string body)`, File: "/repo/Functions/OrderFunction.cs", LineStart: 6, LineEnd: 9},
		{ID: "queue:OrderQueue", Name: "OrderQueue", Kind: "queue", Signature: "queue OrderQueue"},
	})
	for _, e := range []store.Edge{
		{FromID: "Shop.Checkout.Pay", ToID: "Shop.OrderService.Complete", Kind: "calls"},
		{FromID: "Shop.OrderService.Complete", ToID: "Shop.OrderCompleted", Kind: "publishes"},
		{FromID: "Shop.OrderService.Complete", ToID: "queue:OrderQueue", Kind: "sends_to"},
		{FromID: "Shop.OrderCompletedHandler.HandleAsync", ToID: "Shop.OrderCompleted", Kind: "handles"},
		{FromID: "Shop.OrderFunction.Run", ToID: "queue:OrderQueue", Kind: "triggered_by"},
	} {
		if err := s.UpsertEdge(e); err != nil {
			t.Fatal(err)
		}
	}
}

func ids(summaries []SymbolSummary) map[string]string {
	out := map[string]string{}
	for _, s := range summaries {
		out[s.ID] = s.Why
	}
	return out
}

func TestGetCallers_HandlerAndTriggeredFunction_ReachSenderAcrossQueue(t *testing.T) {
	s := newTestStore(t)
	seedQueueCorpus(t, s)
	engine := New(s, Options{})

	handlerCallers, err := engine.GetCallers("Shop.OrderCompletedHandler.HandleAsync")
	if err != nil {
		t.Fatal(err)
	}
	if why, ok := ids(handlerCallers)["Shop.OrderService.Complete"]; !ok || why != "async: publishes Shop.OrderCompleted, which triggers this" {
		t.Errorf("handler callers = %+v", handlerCallers)
	}

	functionCallers, _ := engine.GetCallers("Shop.OrderFunction.Run")
	if _, ok := ids(functionCallers)["Shop.OrderService.Complete"]; !ok {
		t.Errorf("function callers = %+v", functionCallers)
	}
}

func TestGetCallers_SenderKeepsDirectCallers(t *testing.T) {
	s := newTestStore(t)
	seedQueueCorpus(t, s)

	callers, _ := New(s, Options{}).GetCallers("Shop.OrderService.Complete")

	got := ids(callers)
	if got["Shop.Checkout.Pay"] != "direct caller" || len(got) != 1 {
		t.Errorf("callers = %+v", callers)
	}
}

func TestGetCallers_QueueAndMessage_ReturnSenders(t *testing.T) {
	s := newTestStore(t)
	seedQueueCorpus(t, s)
	engine := New(s, Options{})

	for _, id := range []string{"queue:OrderQueue", "Shop.OrderCompleted"} {
		callers, _ := engine.GetCallers(id)
		if _, ok := ids(callers)["Shop.OrderService.Complete"]; !ok {
			t.Errorf("%s callers = %+v", id, callers)
		}
	}
}

func TestGetCallees_SenderReachesHandlerAndFunction(t *testing.T) {
	s := newTestStore(t)
	seedQueueCorpus(t, s)

	callees, _ := New(s, Options{}).GetCallees("Shop.OrderService.Complete")

	got := ids(callees)
	if got["Shop.OrderCompletedHandler.HandleAsync"] != "async: handles Shop.OrderCompleted" {
		t.Errorf("callees = %+v", callees)
	}
	if got["Shop.OrderFunction.Run"] != "async: triggered_by queue:OrderQueue" {
		t.Errorf("callees = %+v", callees)
	}
}

func TestGetFlow_IncludesAsyncNeighbours(t *testing.T) {
	s := newTestStore(t)
	seedQueueCorpus(t, s)

	flow, err := New(s, Options{}).GetFlow("Shop.OrderService.Complete")
	if err != nil {
		t.Fatal(err)
	}
	var callees []string
	for _, c := range flow.Callees {
		callees = append(callees, c.ID)
	}
	if len(callees) != 2 {
		t.Errorf("flow callees = %v, want handler and function", callees)
	}
}

func TestGetImpact_MessageType_IncludesPublisherHandlerAndUpstreamCallers(t *testing.T) {
	s := newTestStore(t)
	seedQueueCorpus(t, s)

	impact, err := New(s, Options{}).GetImpact("Shop.OrderCompleted")
	if err != nil {
		t.Fatal(err)
	}
	got := ids(impact.Implementation)
	for _, want := range []string{"Shop.OrderService.Complete", "Shop.OrderCompletedHandler.HandleAsync", "Shop.Checkout.Pay"} {
		if _, ok := got[want]; !ok {
			t.Errorf("impact missing %s; got %+v", want, impact.Implementation)
		}
	}
}

func TestCSharpClassification(t *testing.T) {
	layers := map[string]ImpactLayer{
		"/repo/Shop/OrderService.cs":                  LayerImplementation,
		"/repo/Shop.Tests/OrderServiceTests.cs":       LayerTest,
		"/repo/Shop.UnitTests/OrderTests.cs":          LayerTest,
		"/repo/tests/Shop/OrderTests.cs":              LayerTest,
		"/repo/Shop/Forms/MainForm.Designer.cs":       LayerGenerated,
		"/repo/Shop/obj/Debug/Shop.GlobalUsings.g.cs": LayerGenerated,
		"/repo/Shop/Contest.cs":                       LayerImplementation,
	}
	for file, want := range layers {
		if got := classifyLayer(file); got != want {
			t.Errorf("classifyLayer(%q) = %s, want %s", file, got, want)
		}
	}
}

func TestKindWeight_CSharpOnlyAffectsCSharpFiles(t *testing.T) {
	csProperty := store.Symbol{Kind: "property", File: "/repo/Shop/Order.cs"}
	csMethod := store.Symbol{Kind: "method", File: "/repo/Shop/Order.cs"}
	tsClass := store.Symbol{Kind: "class", File: "/repo/web/order.ts"}

	if kindWeight(csProperty) >= kindWeight(csMethod) {
		t.Error("C# property should rank below method")
	}
	if kindWeight(tsClass) != 0 {
		t.Errorf("TS class weight changed to %v", kindWeight(tsClass))
	}
	if generatedPenalty(store.Symbol{File: "/repo/Shop/MainForm.Designer.cs"}) >= 0 {
		t.Error("Designer.cs should be penalized")
	}
}

func TestCodegenDirectories_AreGenerated(t *testing.T) {
	for file, want := range map[string]bool{
		"/repo/admin/src/backend-client/auto-generated/apiClient.ts": true,
		"/repo/web/src/__generated__/graphql.ts":                     true,
		"/repo/admin/src/lib/price-label-api.ts":                     false,
		"/repo/admin/src/auto-generated-notes.ts":                    false,
	} {
		if got := isGenerated(file); got != want {
			t.Errorf("isGenerated(%q) = %v, want %v", file, got, want)
		}
		if got := generatedPenalty(store.Symbol{File: file}) < 0; got != want {
			t.Errorf("generatedPenalty(%q) negative = %v, want %v", file, got, want)
		}
	}
}
