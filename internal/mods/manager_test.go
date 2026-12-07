package mods

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

const sample = "Plugins/Tracks/Tracks.dll"

func testManager(t *testing.T) Manager {
	t.Helper()
	m := Manager{Root: t.TempDir(), Packages: fstest.MapFS{}}
	if err := m.writeRegular("Profile.xml", []byte("<Profile/>")); err != nil {
		t.Fatal(err)
	}
	return m
}

func addPackage(t *testing.T, m Manager, e Entry, files map[string]string) {
	t.Helper()
	m.Packages.(fstest.MapFS)[e.Package] = &fstest.MapFile{Data: zipBytes(t, files)}
}

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func statusIs(t *testing.T, m Manager, e Entry, expected string) {
	t.Helper()
	if got, err := m.Status(e); got != expected || err != nil {
		t.Fatalf("status = %q, %v; want %q", got, err, expected)
	}
}

func bytesAre(t *testing.T, m Manager, path, expected string) {
	t.Helper()
	if got, err := m.readRegular(path); string(got) != expected || err != nil {
		t.Fatalf("read %s = %q, %v; want %q", path, got, err, expected)
	}
}

func TestInstallUpdateRepairAndRestore(t *testing.T) {
	m := testManager(t)
	other := "Plugins/Another.dll"
	oldExtra := "Plugins/Tracks/old.cfg"
	e := Entry{ID: "tracks", Version: "1.0", Package: "v1.zip", Files: []string{sample, oldExtra}}
	addPackage(t, m, e, map[string]string{sample: "installed-v1", oldExtra: "v1 extra"})
	statusIs(t, m, e, StatusAvailable)
	if err := m.writeRegular(sample, []byte("manual-original")); err != nil {
		t.Fatal(err)
	}
	if err := m.writeRegular(other, []byte("other mod")); err != nil {
		t.Fatal(err)
	}
	statusIs(t, m, e, StatusExisting)
	if err := m.Install(e); err != nil {
		t.Fatal(err)
	}
	statusIs(t, m, e, StatusInstalled)
	bytesAre(t, m, sample, "installed-v1")

	e.Version, e.Package, e.Files = "2.0", "v2.zip", []string{sample}
	addPackage(t, m, e, map[string]string{sample: "installed-v2"})
	statusIs(t, m, e, StatusUpdate)
	if err := m.Install(e); err != nil {
		t.Fatal(err)
	}
	bytesAre(t, m, sample, "installed-v2")
	bytesAre(t, m, oldExtra, "")
	statusIs(t, m, e, StatusInstalled)

	if err := m.deleteRegular(sample); err != nil {
		t.Fatal(err)
	}
	statusIs(t, m, e, StatusRepair)
	if err := m.Install(e); err != nil {
		t.Fatal(err)
	}
	statusIs(t, m, e, StatusInstalled)

	if err := m.Remove(e); err != nil {
		t.Fatal(err)
	}
	bytesAre(t, m, sample, "manual-original")
	bytesAre(t, m, other, "other mod")
	statusIs(t, m, e, StatusExisting)
}

func TestUnlistedEntriesRemainRemovable(t *testing.T) {
	m := testManager(t)
	listed := Entry{ID: "listed", Name: "Listed", Version: "1.0.0", Package: "listed.zip", Files: []string{"Plugins/Listed.dll"}}
	removed := Entry{ID: "tracks", Name: "Smooth Tracks", Version: "2.0.0", Package: "tracks.zip", Files: []string{sample}}
	legacy := Entry{ID: "older", Version: "1.0.0", Package: "older.zip", Files: []string{"Plugins/Older.dll"}}
	if err := m.writeRegular(sample, []byte("previous user file")); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []Entry{listed, removed, legacy} {
		addPackage(t, m, entry, map[string]string{entry.Files[0]: "managed version"})
		if err := m.Install(entry); err != nil {
			t.Fatal(err)
		}
	}
	fresh := Manager{Root: m.Root}
	latest := []Entry{listed}
	rows, err := fresh.Unlisted(latest)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != legacy.ID || rows[0].Name != legacy.ID || rows[1].ID != removed.ID || rows[1].Name != removed.Name {
		t.Fatalf("unexpected unlisted entries: %+v", rows)
	}
	for _, row := range rows {
		if !row.Hidden || row.State != "retired" || row.Installable() || row.Package != "" {
			t.Fatalf("unexpected unlisted lifecycle: %+v", row)
		}
		statusIs(t, fresh, row, StatusInstalled)
	}
	row := rows[1]
	if row.Version != removed.Version || !slices.Equal(row.Files, removed.Files) {
		t.Fatalf("unlisted receipt metadata changed: %+v", row)
	}
	if err := fresh.Remove(row); err != nil {
		t.Fatal(err)
	}
	bytesAre(t, fresh, sample, "previous user file")
	remaining, err := fresh.Unlisted(latest)
	if err != nil || len(remaining) != 1 || remaining[0].ID != legacy.ID {
		t.Fatalf("unlisted after removal = %+v, %v", remaining, err)
	}
}

func TestHiddenEntryCannotBeInstalled(t *testing.T) {
	m := testManager(t)
	e := Entry{ID: "tracks", Version: "1.0.0", Package: "tracks.zip", Files: []string{sample}, State: "available"}
	addPackage(t, m, e, map[string]string{sample: "plugin"})
	e.Hidden = true
	if err := m.Install(e); err == nil {
		t.Fatal("installed a hidden entry")
	}
	bytesAre(t, m, sample, "")
}

func TestAdoptIdenticalAndProtectEditedFiles(t *testing.T) {
	m := testManager(t)
	e := Entry{ID: "tracks", Version: "1.0", Package: "tracks.zip", Files: []string{sample}}
	addPackage(t, m, e, map[string]string{sample: "installed"})
	if err := m.writeRegular(sample, []byte("installed")); err != nil {
		t.Fatal(err)
	}
	if err := m.Install(e); err != nil {
		t.Fatal(err)
	}
	if err := m.writeRegular(sample, []byte("my edits")); err != nil {
		t.Fatal(err)
	}
	if err := m.Install(e); err == nil {
		t.Fatal("reinstall overwrote an edited file")
	}
	if err := m.Remove(e); err == nil {
		t.Fatal("removal removed an edited file")
	}
	bytesAre(t, m, sample, "my edits")
	if err := m.writeRegular(sample, []byte("installed")); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(e); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(m.Root, filepath.FromSlash(sample)))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("adopted file is still present: %v", err)
	}
}

func TestImportAndProtectOwnership(t *testing.T) {
	m := testManager(t)
	e := Entry{ID: "tracks", Files: []string{sample}}
	archive := filepath.Join(t.TempDir(), "original.zip")
	if err := os.WriteFile(archive, zipBytes(t, map[string]string{
		"release/Tracks/Tracks.dll": "imported",
		"release/README.md":         "excluded",
	}), 0600); err != nil {
		t.Fatal(err)
	}
	statusIs(t, m, e, StatusUnavailable)
	if err := m.Import(e, archive); err != nil {
		t.Fatal(err)
	}
	statusIs(t, m, e, StatusInstalled)
	bytesAre(t, m, sample, "imported")
	bytesAre(t, m, "Plugins/README.md", "")

	other := Entry{ID: "other", Version: "1.0", Package: "other.zip", Files: []string{sample}}
	addPackage(t, m, other, map[string]string{sample: "unrelated"})
	if err := m.Install(other); err == nil {
		t.Fatal("other mod replaced file already owned by tracks")
	}
	bytesAre(t, m, sample, "imported")
}

func TestRejectUnsafeAndMismatchedPackages(t *testing.T) {
	m := testManager(t)
	e := Entry{ID: "tracks", Version: "1.0", Package: "tracks.zip", Files: []string{sample}}
	for name, files := range map[string]map[string]string{
		"traversal":      {"../unsafe.dll": "escape"},
		"reserved":       {"Plugins/CON.dll": "device"},
		"duplicate case": {sample: "desired", "plugins/tracks/tracks.dll": "duplicate"},
		"unexpected":     {"Plugins/Other.dll": "unrelated"},
		"ads":            {"Plugins/file.dll:stream": "unexpected stream"},
	} {
		t.Run(name, func(t *testing.T) {
			addPackage(t, m, e, files)
			if err := m.Install(e); err == nil {
				t.Fatal("invalid archive was accepted")
			}
			bytesAre(t, m, sample, "")
		})
	}
}

func TestRejectLinkedPluginDirectory(t *testing.T) {
	m := testManager(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(m.Root, "Plugins")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	e := Entry{ID: "tracks", Version: "1.0", Package: "tracks.zip", Files: []string{sample}}
	addPackage(t, m, e, map[string]string{sample: "installed"})
	if err := m.Install(e); err == nil {
		t.Fatal("installation followed linked Plugins directory")
	}
	contents, err := os.ReadDir(outside)
	if err != nil || len(contents) != 0 {
		t.Fatalf("linked folder contents = %v, %v", contents, err)
	}
}

func TestInterruptedTransactionRecoversBeforeNextInstall(t *testing.T) {
	m := testManager(t)
	item := fileChange{Path: sample, Before: digest([]byte("manual")), After: digest([]byte("unfinished"))}
	raw, err := json.Marshal([]fileChange{item})
	if err != nil {
		t.Fatal(err)
	}
	for target, data := range map[string][]byte{
		snapshotPath(0): []byte("manual"),
		journalPath:     raw,
		sample:          []byte("unfinished"),
	} {
		if err := m.writeRegular(target, data); err != nil {
			t.Fatal(err)
		}
	}
	e := Entry{ID: "tracks", Version: "1.0", Package: "tracks.zip", Files: []string{sample}}
	addPackage(t, m, e, map[string]string{sample: "installed"})
	if err := m.Install(e); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(e); err != nil {
		t.Fatal(err)
	}
	bytesAre(t, m, sample, "manual")
	bytesAre(t, m, journalPath, "")
}

func TestProfileLockRejectsAnotherWriter(t *testing.T) {
	m := testManager(t)
	held, err := m.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if acquired, err := m.lock(); err == nil {
		acquired.Close()
		t.Fatal("second profile lock succeeded")
	}
}

func TestImportSupplementsDocumentationFromBundle(t *testing.T) {
	m := testManager(t)
	doc := "Plugins/Tracks/LICENSE.txt"
	e := Entry{ID: "tracks", Version: "1.0", Package: "bundled.zip", Files: []string{sample, doc}}
	addPackage(t, m, e, map[string]string{sample: "bundled", doc: "known licence"})
	originalZIP := filepath.Join(t.TempDir(), "original.zip")
	originalDLL := filepath.Join(t.TempDir(), "Tracks.dll")
	for file, data := range map[string][]byte{
		originalZIP: zipBytes(t, map[string]string{"Tracks/Tracks.dll": "from zip"}),
		originalDLL: []byte("from dll"),
	} {
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Import(e, originalZIP); err != nil {
		t.Fatal(err)
	}
	bytesAre(t, m, sample, "from zip")
	bytesAre(t, m, doc, "known licence")
	if err := m.Import(e, originalDLL); err != nil {
		t.Fatal(err)
	}
	bytesAre(t, m, sample, "from dll")
	bytesAre(t, m, doc, "known licence")
}

func TestImportCannotFillMissingRuntimeFromBundle(t *testing.T) {
	m := testManager(t)
	dependency := "Plugins/Tracks/Dependency.dll"
	e := Entry{ID: "tracks", Version: "1.0", Package: "bundled.zip", Files: []string{sample, dependency}}
	addPackage(t, m, e, map[string]string{sample: "bundled", dependency: "bundled dependency"})
	archive := filepath.Join(t.TempDir(), "incomplete.zip")
	if err := os.WriteFile(archive, zipBytes(t, map[string]string{sample: "incomplete"}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.Import(e, archive); err == nil {
		t.Fatal("import took a missing runtime dependency from the bundle")
	}
	bytesAre(t, m, sample, "")
}

func TestCatalogueChecksumChangeAndRetirement(t *testing.T) {
	m := testManager(t)
	legacy := Entry{ID: "tracks", Version: "1.2.0", Package: "old.zip", Files: []string{sample}}
	addPackage(t, m, legacy, map[string]string{sample: "legacy"})
	if err := m.Install(legacy); err != nil {
		t.Fatal(err)
	}

	republished := legacy
	republished.Package = "new.zip"
	republished.DownloadURL = "https://github.com/maxbelbin/MAXsys/releases/download/update/tracks.zip"
	republished.BaselineSHA256 = digest(m.Packages.(fstest.MapFS)[legacy.Package].Data)
	addPackage(t, m, republished, map[string]string{sample: "republished"})
	republished.SHA256 = digest(m.Packages.(fstest.MapFS)[republished.Package].Data)
	statusIs(t, m, republished, StatusUpdate)
	if err := m.Install(republished); err != nil {
		t.Fatal(err)
	}
	statusIs(t, m, republished, StatusInstalled)
	bytesAre(t, m, sample, "republished")
	legacy.SHA256 = republished.BaselineSHA256
	statusIs(t, m, legacy, StatusNewer)
	if err := m.Install(legacy); err == nil {
		t.Fatal("cached newer release could be replaced with the bundled archive")
	}

	retired := republished
	retired.State = "retired"
	retired.Package = ""
	statusIs(t, m, retired, StatusInstalled)
	if err := m.Install(retired); err == nil {
		t.Fatal("retired package could be installed")
	}
	if err := m.Remove(retired); err != nil {
		t.Fatal(err)
	}
	bytesAre(t, m, sample, "")
}

func TestRejectDowngradeAndChecksumMismatch(t *testing.T) {
	m := testManager(t)
	current := Entry{ID: "tracks", Version: "1.12.0", Package: "new.zip", Files: []string{sample}}
	addPackage(t, m, current, map[string]string{sample: "current"})
	if err := m.Install(current); err != nil {
		t.Fatal(err)
	}
	old := current
	old.Version = "1.2.0"
	statusIs(t, m, old, StatusNewer)
	if err := m.Install(old); err == nil {
		t.Fatal("downgrade accepted")
	}
	current.SHA256 = digest([]byte("untrusted package bytes"))
	if err := m.Install(current); err == nil {
		t.Fatal("incorrect checksum accepted")
	}
	bytesAre(t, m, sample, "current")
}
