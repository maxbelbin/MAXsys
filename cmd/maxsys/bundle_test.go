package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"maxsys/internal/mods"
)

func TestCatalogPackages(t *testing.T) {
	entries, packages, err := loadBundle()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Profile.xml"), []byte("<Profile/>"), 0600); err != nil {
		t.Fatal(err)
	}
	manager := mods.Manager{Root: root, Packages: packages}
	for _, entry := range entries {
		t.Run(entry.ID, func(t *testing.T) {
			if entry.Mode != "" {
				payload, err := fs.ReadFile(packages, entry.Package)
				if err != nil {
					t.Fatal(err)
				}
				archive, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
				if err != nil {
					t.Fatal(err)
				}
				for _, file := range entry.Files {
					if _, err := fs.Stat(archive, file); err != nil {
						t.Fatal(err)
					}
				}
				return
			}
			if err := manager.Install(entry); err != nil {
				t.Fatal(err)
			}
			status, err := manager.Status(entry)
			if err != nil || status != mods.StatusInstalled {
				t.Fatalf("status after install = %q, %v", status, err)
			}
		})
	}
	for _, entry := range entries {
		if entry.Mode != "" {
			continue
		}
		if err := manager.Remove(entry); err != nil {
			t.Fatal(err)
		}
		status, err := manager.Status(entry)
		if err != nil || status != mods.StatusAvailable {
			t.Fatalf("%s status after removal = %q, %v", entry.ID, status, err)
		}
	}
}
