package clitools

import (
	"context"
	"encoding/json"
	"testing"
)

func codexCatalogEntry(t *testing.T, path, slug string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(readTestFile(t, path)), &doc); err != nil {
		t.Fatal(err)
	}
	for _, item := range doc["models"].([]any) {
		entry := item.(map[string]any)
		if entry["slug"] == slug {
			return entry
		}
	}
	t.Fatalf("catalog has no %s", slug)
	return nil
}

func codexEntryEfforts(entry map[string]any) []string {
	var out []string
	for _, item := range entry["supported_reasoning_levels"].([]any) {
		out = append(out, item.(map[string]any)["effort"].(string))
	}
	return out
}

func TestCodexCatalogRefreshesKnownKiroEffortLevels(t *testing.T) {
	ctx := context.Background()
	home := isolate(t)
	tool := &CodexTool{}
	r := NewRegistry()
	catPath := tool.catalogPath(home)
	writeTestFile(t, catPath, `{"models":[
		{"slug":"kiro/gpt-5.6-sol","display_name":"Kiro GPT 5.6 Sol","priority":0,"default_reasoning_level":"medium","supported_reasoning_levels":[
			{"effort":"none","description":"No additional reasoning before responding"},
			{"effort":"medium","description":"Balances speed and reasoning depth for everyday tasks"},
			{"effort":"high","description":"Custom high"},
			{"effort":"max","description":"Maximum reasoning depth for the hardest problems"}]}
	]}`)
	settings := func(levels ...string) Settings {
		return Settings{
			BaseURL: testSettings.BaseURL,
			APIKey:  testSettings.APIKey,
			Model:   "kiro/gpt-5.6-sol",
			CodexModel: &CodexModelMetadata{
				EffortLevels: levels,
				EffortKnown:  true,
			},
		}
	}

	// Kiro now declares ultra: the existing entry gains it and keeps custom descriptions.
	if _, err := r.Configure(ctx, tool, home, settings("none", "low", "medium", "high", "xhigh", "max", "ultra")); err != nil {
		t.Fatal(err)
	}
	entry := codexCatalogEntry(t, catPath, "kiro/gpt-5.6-sol")
	if got := codexEntryEfforts(entry); len(got) != 7 || got[6] != "ultra" {
		t.Fatalf("levels = %v, want ultra appended", got)
	}
	if desc := entry["supported_reasoning_levels"].([]any)[3].(map[string]any)["description"]; desc != "Custom high" {
		t.Fatalf("custom description lost: %v", desc)
	}
	if entry["default_reasoning_level"] != "medium" {
		t.Fatalf("default = %v, want medium", entry["default_reasoning_level"])
	}
	refreshed := readTestFile(t, catPath)

	// Saving again with the same levels is idempotent.
	if _, err := r.Configure(ctx, tool, home, settings("none", "low", "medium", "high", "xhigh", "max", "ultra")); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, catPath); got != refreshed {
		t.Fatal("repeated save altered the catalog")
	}

	// Withdrawn levels are removed and an invalid default is replaced.
	if _, err := r.Configure(ctx, tool, home, settings("low", "high")); err != nil {
		t.Fatal(err)
	}
	entry = codexCatalogEntry(t, catPath, "kiro/gpt-5.6-sol")
	if got := codexEntryEfforts(entry); len(got) != 2 || got[0] != "low" || got[1] != "high" {
		t.Fatalf("levels = %v, want [low high]", got)
	}
	if entry["default_reasoning_level"] != "high" {
		t.Fatalf("default = %v, want high", entry["default_reasoning_level"])
	}

	// A model whose live schema declares no effort ends up with no levels and no default.
	if _, err := r.Configure(ctx, tool, home, settings()); err != nil {
		t.Fatal(err)
	}
	entry = codexCatalogEntry(t, catPath, "kiro/gpt-5.6-sol")
	if got := entry["supported_reasoning_levels"].([]any); len(got) != 0 {
		t.Fatalf("levels = %v, want none", got)
	}
	if _, has := entry["default_reasoning_level"]; has {
		t.Fatalf("default should be removed: %v", entry["default_reasoning_level"])
	}
}

func TestCodexCatalogKeepsLevelsWhenEffortUnknown(t *testing.T) {
	ctx := context.Background()
	home := isolate(t)
	tool := &CodexTool{}
	r := NewRegistry()
	catPath := tool.catalogPath(home)
	const seed = `{"models":[{"slug":"kiro/claude-opus-5.5","priority":0,"default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"medium","description":"m"}]}]}`
	writeTestFile(t, catPath, seed)

	// Live catalog unavailable (e.g. network failure): existing levels stay untouched.
	if _, err := r.Configure(ctx, tool, home, Settings{
		BaseURL:    testSettings.BaseURL,
		APIKey:     testSettings.APIKey,
		Model:      "kiro/claude-opus-5.5",
		CodexModel: &CodexModelMetadata{ContextWindow: 1000000},
	}); err != nil {
		t.Fatal(err)
	}
	entry := codexCatalogEntry(t, catPath, "kiro/claude-opus-5.5")
	if got := codexEntryEfforts(entry); len(got) != 1 || got[0] != "medium" || entry["default_reasoning_level"] != "medium" {
		t.Fatalf("levels changed without a live schema: %#v", entry)
	}
}
