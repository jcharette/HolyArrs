package plugins

import (
	"reflect"
	"slices"
	"testing"
)

func TestScopeGroups(t *testing.T) {
	for _, c := range []struct {
		name    string
		actions []string
		want    []ScopeGroup
	}{
		{"none", nil, nil},
		{"read only", []string{"library.read"}, []ScopeGroup{{ID: "library", Scopes: []string{"library.read"}}}},
		{"change and read", []string{"library.read", "library.change"}, []ScopeGroup{{ID: "library", Change: true, Scopes: []string{"library.change", "library.read"}}}},
		{"red lines", []string{"network.forward", "files.rename.change", "library.delete"}, []ScopeGroup{
			{ID: "library", Change: true, Scopes: []string{"library.delete"}, Warnings: []string{"delete"}},
			{ID: "files", Change: true, Scopes: []string{"files.rename.change"}, Warnings: []string{"files"}},
			{ID: "network", Change: true, Scopes: []string{"network.forward"}, Warnings: []string{"forward"}},
		}},
		{"artwork", []string{"library.artwork.set"}, []ScopeGroup{{ID: "library", Change: true, Scopes: []string{"library.artwork.set"}, Warnings: []string{"artwork"}}}},
		{"messages", []string{"alerts.webhooks.send"}, []ScopeGroup{{ID: "alerts", Change: true, Scopes: []string{"alerts.webhooks.send"}, Warnings: []string{"notify"}}}},
		{"botcheck", []string{"sources.botcheck"}, []ScopeGroup{{ID: "sources", Change: true, Scopes: []string{"sources.botcheck"}, Warnings: []string{"forward"}}}},
		{"ratings", []string{"sources.metadata"}, []ScopeGroup{{ID: "sources", Change: true, Scopes: []string{"sources.metadata"}, Warnings: []string{"ratings"}}}},
		{"subtitle site", []string{"sources.subtitles"}, []ScopeGroup{{ID: "sources", Change: true, Scopes: []string{"sources.subtitles"}, Warnings: []string{"subtitles"}}}},
		{"pages only, no outside access words (#1425)", []string{"pages.add", "pages.home-widget"}, []ScopeGroup{{ID: "pages", Change: true, Scopes: []string{"pages.add", "pages.home-widget"}}}},
		{"system logs and schedules", []string{"system.logs.read", "system.schedules.change"}, []ScopeGroup{{ID: "system", Change: true, Scopes: []string{"system.logs.read", "system.schedules.change"}}}},
		{"assistant tools", []string{"assistant.tools"}, []ScopeGroup{{ID: "pages", Change: true, Scopes: []string{"assistant.tools"}}}},
		{"title sections", []string{"pages.title-section"}, []ScopeGroup{{ID: "pages", Change: true, Scopes: []string{"pages.title-section"}, Warnings: []string{"sections"}}}},
		{"search sections", []string{"pages.search-section"}, []ScopeGroup{{ID: "pages", Change: true, Scopes: []string{"pages.search-section"}, Warnings: []string{"search-sections"}}}},
		{"downloader", []string{"sources.downloader"}, []ScopeGroup{{ID: "sources", Change: true, Scopes: []string{"sources.downloader"}, Warnings: []string{"downloader"}}}},
	} {
		if got := scopeGroups(&Access{Actions: c.actions}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// An old Tailscale granted network.forward at the 1.3.0 upgrade (kept, not in
// its manifest) still shows the forwarding group and its red warning.
func TestScopeGroupsWithKeptForward(t *testing.T) {
	a := &Access{Actions: []string{"library.read"}}
	gs := scopeGroups(withKept(a, []string{"network.forward"}))
	found := false
	for _, g := range gs {
		if slices.Contains(g.Scopes, "network.forward") && len(g.Warnings) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no warned group for a kept network.forward: %+v", gs)
	}
	if len(a.Actions) != 1 {
		t.Fatalf("withKept changed the manifest's access: %v", a.Actions)
	}
}
