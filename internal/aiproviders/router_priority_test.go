package aiproviders

import (
	"context"
	"encoding/json"
	"itmap/internal/integrations/aihttp"
	"itmap/internal/profiles"
	"slices"
	"testing"
	"time"
)

func TestRouterOrder(t *testing.T) {
	c := parseRouterCache(`[{"id":"a"},{"id":"b"}]`)
	ab, ba := []string{"a", "b"}, []string{"b", "a"}
	for _, bad := range [][]string{{"a"}, {"a", "a"}, {"a", "c"}} {
		if c.change(RouterOrder{Expected: ab, Order: bad}) == nil {
			t.Fatal(bad)
		}
	}
	if err := c.change(RouterOrder{Expected: ab, Order: ba}); err != nil {
		t.Fatal(err)
	}
	if c.change(RouterOrder{Expected: ab}) != ErrChanged {
		t.Fatal("stale")
	}
	for _, models := range [][]map[string]any{c.Ranked, {}, {{"id": "new"}, {"id": "a"}, {"id": "b"}}} {
		c.Ranked = models
		raw, primary, err := c.encode()
		if err != nil || len(models) > 0 && primary != "b" {
			t.Fatal(raw, primary, err)
		}
		c = parseRouterCache(raw)
		if !slices.Equal(c.Order, ba) || !slices.Equal(modelIDs(models), modelIDs(c.Ranked)) {
			t.Fatal(raw)
		}
	}
	if err := c.change(RouterOrder{Expected: []string{"b", "a", "new"}, Manual: true}); err != nil {
		t.Fatal(err)
	}
	if _, id, _ := c.encode(); id != "new" {
		t.Fatal(id)
	}
}

func TestRouterBestStartsAtFirstCompatibleModel(t *testing.T) {
	for _, task := range []string{"cover_letter", "relevance", "connection_test", "vacancy_extraction", "vacancy_role"} {
		stamp := time.Now().UTC().Format(time.RFC3339Nano)
		old := "second"
		store := &routerMemory{generation: "CI_GENERATION", key: "CI_KEY", row: RouterSnapshot{Configured: true, Revision: 1, Status: "connected", SyncedAt: &stamp, ActiveTest: &old, Models: []map[string]any{{"id": "first", "supports_structured_outputs": true}, {"id": "second", "supports_structured_outputs": true}}}}
		g := NewGenerator(nil, NewRouterService(store))
		calls := []json.RawMessage{}
		client := &sequenceCompletion{responses: []json.RawMessage{json.RawMessage(`{"model":"first","choices":[{"message":{"content":"91"}}]}`)}, calls: &calls}
		g.factory = func(aihttp.Provider, string) (CompletionTransport, error) { return client, nil }
		result, err := g.run(context.Background(), GenerationRequest{Task: task, Messages: []Message{{Role: "user", Content: "CI"}}, MaxTokens: 1024}, profiles.ModelInput{Provider: "openrouter", OpenRouterModel: "best_free"}, nil)
		if err != nil || !slices.Equal(result.Attempted, []string{"first"}) {
			t.Fatal(task, err, result)
		}
	}
}

func TestStructuredRouterLimit(t *testing.T) {
	now := time.Now()
	stamp := now.UTC().Format(time.RFC3339Nano)
	store := &routerMemory{generation: "CI_GENERATION", key: "CI_KEY", row: RouterSnapshot{Configured: true, Revision: 1, Status: "connected", SyncedAt: &stamp, Models: []map[string]any{{"id": "first", "supports_structured_outputs": true}, {"id": "unsupported"}, {"id": "second", "supports_structured_outputs": true}}}}
	g := NewGenerator(nil, NewRouterService(store))
	g.Router.now = func() time.Time { return now }
	var calls []json.RawMessage
	limit := json.RawMessage(`{"status":429}`)
	ok := json.RawMessage(`{"model":"second","choices":[{"message":{"content":"91"}}]}`)
	client := &sequenceCompletion{responses: []json.RawMessage{limit, ok, limit, json.RawMessage(`{}`), json.RawMessage(`{"status":400}`)}, calls: &calls}
	g.factory = func(aihttp.Provider, string) (CompletionTransport, error) { return client, nil }
	run := func(task string) (AIResult, error) {
		return g.run(context.Background(), GenerationRequest{Task: task, Messages: []Message{{Role: "user", Content: "CI"}}, MaxTokens: 1024}, profiles.ModelInput{Provider: "openrouter", OpenRouterModel: "best_free"}, nil)
	}
	if r, e := run("vacancy_extraction"); e != nil || !r.Fallback || !slices.Equal(r.Attempted, []string{"first", "second"}) {
		t.Fatal(r, e)
	}
	if r, e := run("vacancy_role"); e != ErrRouterLimited || !slices.Equal(r.Attempted, []string{"second"}) {
		t.Fatal(r, e)
	}
	if r, e := run("vacancy_extraction"); e != ErrRouterLimited || len(r.Attempted) != 0 || len(calls) != 3 {
		t.Fatal(r, e)
	}
	now = now.Add(RouterCooldown)
	for range 2 {
		if r, e := run("vacancy_extraction"); e == nil || e == ErrRouterLimited || !slices.Equal(r.Attempted, []string{"first"}) {
			t.Fatal(r, e)
		}
	}
}
