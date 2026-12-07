package main

import (
	"embed"
	"encoding/json"
	"io/fs"

	"maxsys/internal/mods"
)

//go:embed bundled/catalog.json bundled/packages/*.zip
var data embed.FS

func loadBundle() ([]mods.Entry, fs.FS, error) {
	bundle, err := fs.Sub(data, "bundled")
	if err != nil {
		return nil, nil, err
	}
	manifest, err := fs.ReadFile(bundle, "catalog.json")
	if err != nil {
		return nil, nil, err
	}
	var entries []mods.Entry
	if err := json.Unmarshal(manifest, &entries); err != nil {
		return nil, nil, err
	}
	return entries, bundle, nil
}
