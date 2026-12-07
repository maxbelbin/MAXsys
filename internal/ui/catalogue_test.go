package ui

import (
	"errors"
	"strings"
	"testing"

	"maxsys/internal/mods"
)

func TestUnavailableLifecycleKeepsInstalledRemoval(t *testing.T) {
	for _, state := range []string{"in-progress", "retired"} {
		t.Run(state, func(t *testing.T) {
			row := catalogueRow{
				entry: mods.Entry{
					State: state, Notes: "Publisher note", Package: "packages/demo.zip",
					Files: []string{"Plugins/Demo.dll"},
				},
				status: mods.StatusInstalled,
			}
			if row.canInstall() || row.canImport() || !row.canRemove() {
				t.Fatal("unavailable plug-ins should only offer removal when already installed")
			}
			if note := row.detailBody(); !strings.Contains(note, row.entry.Notes) || !strings.Contains(note, "remove") {
				t.Fatalf("details should include the publisher's lifecycle note and removal availability, got %q", note)
			}
			row.status = mods.StatusUnavailable
			if row.canRemove() {
				t.Fatal("a plug-in that isn't installed must not offer removal")
			}
		})
	}
}

func TestNewerCatalogueCopyPreventsAutomaticDowngrade(t *testing.T) {
	row := catalogueRow{entry: mods.Entry{Package: "packages/demo.zip"}, status: mods.StatusNewer}
	if row.canInstall() || !row.canRemove() {
		t.Fatal("a newer installed version should allow removal and disallow automatic replacement")
	}
}

func TestCatalogueStatusFilters(t *testing.T) {
	cases := []struct {
		name, state, status string
		err                 error
		hidden              bool
		filters             []catalogueFilter
	}{
		{name: "fresh install", status: mods.StatusAvailable, filters: []catalogueFilter{filterAvailable}},
		{name: "profile not selected", status: "Select profile", filters: []catalogueFilter{filterAvailable}},
		{name: "installed", status: mods.StatusInstalled, filters: []catalogueFilter{filterInstalled}},
		{name: "update", status: mods.StatusUpdate, filters: []catalogueFilter{filterInstalled, filterUpdates}},
		{name: "retired installed", state: "retired", status: mods.StatusInstalled, filters: []catalogueFilter{filterInstalled, filterRetired}},
		{name: "retired stale update", state: "retired", status: mods.StatusUpdate, filters: []catalogueFilter{filterInstalled, filterRetired}},
		{name: "hidden installed", state: "retired", status: mods.StatusInstalled, hidden: true, filters: []catalogueFilter{filterInstalled, filterRetired}},
		{name: "hidden needs repair", state: "retired", status: mods.StatusRepair, hidden: true, filters: []catalogueFilter{filterInstalled, filterRetired, filterNeedsAttention}},
		{name: "hidden absent", state: "retired", status: mods.StatusUnavailable, hidden: true},
		{name: "hidden unmanaged files", state: "retired", status: mods.StatusExisting, hidden: true},
		{name: "work in progress", state: "in-progress", status: mods.StatusAvailable, filters: []catalogueFilter{filterInProgress}},
		{name: "installed elsewhere", status: statusOtherProfile, filters: []catalogueFilter{filterInstalled}},
		{name: "repair", status: mods.StatusRepair, filters: []catalogueFilter{filterInstalled, filterNeedsAttention}},
		{name: "unmanaged files", status: mods.StatusExisting, filters: []catalogueFilter{filterNeedsAttention}},
		{name: "failed check", err: errors.New("check failed"), filters: []catalogueFilter{filterNeedsAttention}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := catalogueRow{entry: mods.Entry{State: tc.state, Hidden: tc.hidden, Package: "packages/demo.zip"}, status: tc.status, err: tc.err}
			want := map[catalogueFilter]bool{filterAll: !tc.hidden || len(tc.filters) > 0}
			for _, filter := range tc.filters {
				want[filter] = true
			}
			for i, label := range catalogueFilters {
				filter := catalogueFilter(i)
				if got := row.matchesFilter(filter); got != want[filter] {
					t.Errorf("filter %s match = %t, want %t", label, got, want[filter])
				}
			}
		})
	}
}

func TestCatalogueSearchUsesRemoteKeywordsAndDetails(t *testing.T) {
	row := catalogueRow{entry: mods.Entry{
		ID: "hold-timers", Name: "Hold Timers", Category: "Tower", State: "in-progress",
		Description: "A countdown for runway holds.", Keywords: []string{"departure sequence", "Timer-Tower"},
	}}
	for _, query := range []string{"", "departure runway", "TIMER-tower", "timerTower", "holdtimers", "in progress"} {
		if !row.matchesSearch(catalogueSearchTerms(query)) {
			t.Errorf("query %q did not match", query)
		}
	}
	for _, query := range []string{"arrival runway", "timer-tower weather"} {
		if row.matchesSearch(catalogueSearchTerms(query)) {
			t.Errorf("query %q matched with a missing term", query)
		}
	}
}
