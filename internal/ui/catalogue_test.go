package ui

import (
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
