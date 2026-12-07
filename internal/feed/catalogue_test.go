package feed

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"maxsys/internal/mods"
)

type responseFunc func(*http.Request) (*http.Response, error)

func (f responseFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func httpReply(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)),
	}
}

func catalogueReply(t *testing.T, entries ...mods.Entry) *http.Response {
	t.Helper()
	data, err := json.Marshal(catalogue{Schema: 1, Plugins: entries})
	if err != nil {
		t.Fatal(err)
	}
	return httpReply(http.StatusOK, string(data))
}

func exampleEntry(id, version, body string) mods.Entry {
	return mods.Entry{
		ID: id, Name: id, Version: version, State: "available",
		Files: []string{"Plugins/" + id + ".dll"}, Package: "packages/" + id + ".zip",
		DownloadURL: "https://github.com/maxbelbin/MAXsys/releases/download/v" + version + "/" + id + ".zip",
		SHA256:      archiveDigest(body),
	}
}

func TestRefreshPreservesCachedAndOmittedEntries(t *testing.T) {
	original := exampleEntry("original", "1.0.0", "old bundle")
	original.State, original.DownloadURL = "", ""
	updated := exampleEntry("original", "1.0.0", "changed archive")
	added := exampleEntry("added", "2.0.0", "other archive")
	work := mods.Entry{ID: "work-in-progress", Name: "Work in progress", State: "in-progress", Notes: "Testing"}

	var calls int
	client := newClient([]mods.Entry{original}, nil, t.TempDir(), responseFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != catalogueURL {
			t.Fatalf("wrong catalogue URL %s", r.URL)
		}
		calls++
		switch calls {
		case 1:
			response := catalogueReply(t, updated, added, work)
			response.Header.Set("ETag", `"catalogue-v1"`)
			return response, nil
		case 2:
			if tag := r.Header.Get("If-None-Match"); tag != `"catalogue-v1"` {
				t.Fatalf("refresh ETag = %q", tag)
			}
			return httpReply(http.StatusNotModified, ""), nil
		case 3:
			return catalogueReply(t, updated, updated), nil
		default:
			return catalogueReply(t, updated, work), nil
		}
	}))
	if got := client.Initial(); len(got) != 1 || got[0].SHA256 != original.SHA256 {
		t.Fatalf("fresh install catalogue = %+v", got)
	}
	for i := 1; i <= 2; i++ {
		entries, err := client.Refresh(context.Background())
		if err != nil || len(entries) != 3 || entries[0].SHA256 != updated.SHA256 || entries[0].BaselineSHA256 != original.SHA256 {
			t.Fatalf("refresh %d = %+v, %v", i, entries, err)
		}
	}
	if _, err := client.Refresh(context.Background()); err == nil {
		t.Fatal("accepted duplicate remote IDs")
	}
	if got := client.Initial(); len(got) != 3 || got[1].State != "available" {
		t.Fatalf("malformed response replaced latest entries: %+v", got)
	}
	entries, err := client.Refresh(context.Background())
	if err != nil || len(entries) != 3 || entries[2].ID != added.ID || entries[2].State != "retired" || !entries[2].Hidden || entries[2].Package != "" {
		t.Fatalf("omitted ID handling = %+v, %v", entries, err)
	}

	offline := newClient([]mods.Entry{original}, nil, client.cacheDir, responseFunc(func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("offline")
	}))
	if _, err := offline.Refresh(context.Background()); err == nil {
		t.Fatal("offline refresh succeeded")
	}
	if got := offline.Initial(); len(got) != 3 || got[0].BaselineSHA256 != original.SHA256 || got[2].State != "retired" || !got[2].Hidden {
		t.Fatalf("offline catalogue = %+v", got)
	}
}

func TestCatalogueRejectsInvalidEntries(t *testing.T) {
	tests := []struct {
		name string
		edit func(*mods.Entry)
	}{
		{"unknown status", func(e *mods.Entry) { e.State = "unknown" }},
		{"hidden installable mod", func(e *mods.Entry) { e.Hidden = true }},
		{"multiline keyword", func(e *mods.Entry) { e.Keywords = []string{"\nnew line"} }},
		{"unsafe ID", func(e *mods.Entry) { e.ID = "a/../../b" }},
		{"outside profile Plugins", func(e *mods.Entry) { e.Files = []string{"Profile.xml"} }},
		{"traversal", func(e *mods.Entry) { e.Files = []string{"Plugins/../../Profile.xml"} }},
		{"reserved Windows name", func(e *mods.Entry) { e.Files = []string{"Plugins/CON.dll"} }},
		{"wrong download mapping", func(e *mods.Entry) { e.Package = "packages/other.zip" }},
		{"unsupported setup mode", func(e *mods.Entry) { e.Mode = "sweatbox" }},
		{"invalid version", func(e *mods.Entry) { e.Version = "latest" }},
		{"unexpected domain", func(e *mods.Entry) { e.DownloadURL = "https://example.com/test.zip" }},
		{"outside project", func(e *mods.Entry) {
			e.DownloadURL = "https://github.com/another-user/MAXsys/releases/download/v1/test.zip"
		}},
		{"other asset name", func(e *mods.Entry) {
			e.DownloadURL = "https://github.com/maxbelbin/MAXsys/releases/download/v1/other.zip"
		}},
		{"unexpected query", func(e *mods.Entry) { e.DownloadURL += "?foo=bar" }},
		{"invalid checksum", func(e *mods.Entry) { e.SHA256 = strings.Repeat("g", 64) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entry := exampleEntry("test", "1.0.0", "original package")
			tc.edit(&entry)
			if err := validateEntry(entry); err == nil {
				t.Fatalf("accepted invalid catalogue entry: %+v", entry)
			}
		})
	}
}

func TestCatalogueLifecycleAndRemoteListingEdits(t *testing.T) {
	draft := mods.Entry{ID: "example", Name: "Example draft", State: "in-progress"}
	released := exampleEntry(draft.ID, "1.0.0", "release archive")
	released.Name = "Example add-on"
	released.Category = "Radar"
	released.Description = "Edited from GitHub"
	released.Notes = "Published the first release"
	released.Keywords = []string{"airspace display"}
	hidden := released
	hidden.State, hidden.Hidden = "retired", true

	stages := []mods.Entry{draft, released, hidden, released}
	var step int
	client := newClient(nil, nil, t.TempDir(), responseFunc(func(_ *http.Request) (*http.Response, error) {
		defer func() { step++ }()
		return catalogueReply(t, stages[step]), nil
	}))
	for _, expected := range stages {
		entries, err := client.Refresh(context.Background())
		if err != nil || len(entries) != 1 {
			t.Fatalf("remote catalogue = %+v, %v", entries, err)
		}
		actual := entries[0]
		if actual.State != expected.State || actual.Hidden != expected.Hidden || actual.Name != expected.Name ||
			actual.Category != expected.Category || actual.Description != expected.Description || actual.Notes != expected.Notes ||
			strings.Join(actual.Keywords, ",") != strings.Join(expected.Keywords, ",") {
			t.Fatalf("remote catalogue entry = %+v, want %+v", actual, expected)
		}
		if len(actual.Keywords) != 0 {
			actual.Keywords[0] = "mutated by UI"
			if client.Initial()[0].Keywords[0] != expected.Keywords[0] {
				t.Fatal("search keywords mutated the cached catalogue")
			}
		}
	}
}

func TestRepositoryCatalogue(t *testing.T) {
	data, err := os.ReadFile("../../catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var published catalogue
	if err := json.Unmarshal(data, &published); err != nil {
		t.Fatal(err)
	}
	if err := validateCatalogue(published); err != nil {
		t.Fatal(err)
	}
}

func TestCachedRetiredEntriesCanOutliveRemoteEntryLimit(t *testing.T) {
	retired := make([]mods.Entry, maxPlugins)
	for i := range retired {
		retired[i] = mods.Entry{ID: fmt.Sprintf("old-%d", i), Name: fmt.Sprintf("Old %d", i), State: "retired"}
	}
	cacheDir := t.TempDir()
	initial := newClient(nil, nil, cacheDir, nil)
	initial.saveCatalogue(retired)
	client := newClient(nil, nil, cacheDir, responseFunc(func(*http.Request) (*http.Response, error) {
		return catalogueReply(t, exampleEntry("new", "1.0.0", "archive")), nil
	}))
	if _, err := client.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := newClient(nil, nil, cacheDir, nil).Initial(); len(got) != maxPlugins+1 || got[0].ID != "new" {
		t.Fatalf("reloaded %d entries", len(got))
	}
}
