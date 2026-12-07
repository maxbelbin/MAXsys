// Package feed reads the public MAXsys catalogue and
// checks downloaded archives against its package hashes.
package feed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"maxsys/internal/mods"
)

const (
	catalogueURL  = "https://raw.githubusercontent.com/maxbelbin/MAXsys/main/catalog.json"
	catalogueSize = 1 << 20
	maxPlugins    = 250
	cacheName     = "catalogue-v1.json"
)

type catalogue struct {
	Schema  int          `json:"schema"`
	Plugins []mods.Entry `json:"plugins"`
}

type cachedCatalogue struct {
	ETag      string    `json:"etag"`
	Catalogue catalogue `json:"catalogue"`
}

type Client struct {
	client      *http.Client
	bundled     []mods.Entry
	bundleFiles fs.FS
	cacheDir    string
	refreshMu   sync.Mutex
	stateMu     sync.Mutex
	current     []mods.Entry
	etag        string
}

// New starts with the last locally cached catalogue, or the bundled version on
// a fresh install. The caller can fetch the online catalogue asynchronously.
func New(bundled []mods.Entry, packages fs.FS) *Client {
	root, err := os.UserCacheDir()
	if err == nil && root != "" {
		root = filepath.Join(root, "MAXsys", "Catalogue")
	} else {
		root = ""
	}
	return newClient(bundled, packages, root, nil)
}

func newClient(bundled []mods.Entry, packages fs.FS, cacheDir string, transport http.RoundTripper) *Client {
	c := &Client{
		client:  &http.Client{Transport: transport, CheckRedirect: checkRedirect},
		bundled: cloneEntries(bundled), bundleFiles: packages, cacheDir: cacheDir,
		current: cloneEntries(bundled),
	}
	if cacheDir == "" {
		return c
	}
	file, err := os.Open(filepath.Join(cacheDir, cacheName))
	if err != nil {
		return c
	}
	defer file.Close()
	data, err := boundedRead(file, 2*catalogueSize)
	if err != nil {
		return c
	}
	var cache cachedCatalogue
	if json.Unmarshal(data, &cache) == nil && validateCatalogueEntries(cache.Catalogue) == nil {
		c.current = c.withKnownEntries(cache.Catalogue.Plugins, bundled)
		c.etag = validETag(cache.ETag)
	}
	return c
}

func (c *Client) Initial() []mods.Entry {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return cloneEntries(c.current)
}

// Refresh checks the canonical GitHub feed. Invalid or interrupted responses
// leave the current catalogue and its on-disk copy available.
func (c *Client) Refresh(ctx context.Context) ([]mods.Entry, error) {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, catalogueURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Cache-Control", "no-cache")
	if c.etag != "" {
		request.Header.Set("If-None-Match", c.etag)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotModified && c.etag != "" {
		return c.Initial(), nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned HTTP %d for the MAXsys catalogue", response.StatusCode)
	}
	data, err := boundedRead(response.Body, catalogueSize)
	if err != nil {
		return nil, fmt.Errorf("read MAXsys catalogue: %w", err)
	}
	var received catalogue
	if err := json.Unmarshal(data, &received); err != nil {
		return nil, fmt.Errorf("read MAXsys catalogue: %w", err)
	}
	if err := validateCatalogue(received); err != nil {
		return nil, err
	}

	next := c.withKnownEntries(received.Plugins, c.Initial())
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.stateMu.Lock()
	c.current = next
	c.stateMu.Unlock()
	c.etag = validETag(response.Header.Get("ETag"))
	if c.cacheDir != "" {
		c.saveCatalogue(next)
	}
	return cloneEntries(next), nil
}

func (c *Client) saveCatalogue(entries []mods.Entry) {
	cache := cachedCatalogue{ETag: c.etag, Catalogue: catalogue{Schema: 1, Plugins: entries}}
	data, err := json.Marshal(cache)
	if err != nil || len(data) > 2*catalogueSize {
		return
	}
	_ = writeFile(filepath.Join(c.cacheDir, cacheName), bytes.NewReader(data))
}

func validETag(tag string) string {
	if len(tag) > 256 || strings.ContainsAny(tag, "\r\n") {
		return ""
	}
	return tag
}

func cloneEntries(entries []mods.Entry) []mods.Entry {
	result := slices.Clone(entries)
	for i := range result {
		result[i].Files = slices.Clone(result[i].Files)
		result[i].Keywords = slices.Clone(result[i].Keywords)
	}
	return result
}

func (c *Client) withKnownEntries(remote, previous []mods.Entry) []mods.Entry {
	entries := cloneEntries(remote)
	present := make(map[string]bool, len(entries))
	baseline := make(map[string]mods.Entry, len(c.bundled))
	for _, entry := range c.bundled {
		baseline[entry.ID] = entry
	}
	for i := range entries {
		entry := &entries[i]
		present[entry.ID] = true
		if entry.State != "available" && entry.Mode == "" {
			entry.Mode, _ = nativeSetup(entry.ID)
		}
		if original := baseline[entry.ID]; original.Version == entry.Version {
			entry.BaselineSHA256 = original.SHA256
		}
	}
	for _, known := range [][]mods.Entry{previous, c.bundled} {
		for _, entry := range known {
			if present[entry.ID] {
				continue
			}
			present[entry.ID] = true
			entry.State = "retired"
			entry.Hidden = true
			entry.Package, entry.DownloadURL, entry.SHA256 = "", "", ""
			entry.Notes = "This plug-in has been removed from the online catalogue."
			entry.Files = slices.Clone(entry.Files)
			entry.Keywords = slices.Clone(entry.Keywords)
			entries = append(entries, entry)
		}
	}
	return entries
}

var validID = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func validateCatalogue(c catalogue) error {
	if len(c.Plugins) > maxPlugins {
		return errors.New("too many plug-ins in the MAXsys catalogue")
	}
	return validateCatalogueEntries(c)
}

func validateCatalogueEntries(c catalogue) error {
	if c.Schema != 1 || c.Plugins == nil {
		return errors.New("invalid MAXsys catalogue schema or plug-in count")
	}
	ids := make(map[string]bool, len(c.Plugins))
	for _, entry := range c.Plugins {
		if ids[entry.ID] {
			return fmt.Errorf("duplicate MAXsys plug-in %q", entry.ID)
		}
		ids[entry.ID] = true
		if err := validateEntry(entry); err != nil {
			return fmt.Errorf("MAXsys catalogue entry %q: %w", entry.ID, err)
		}
	}
	return nil
}

func validateEntry(entry mods.Entry) error {
	if len(entry.ID) > 64 || !validID.MatchString(entry.ID) || strings.TrimSpace(entry.Name) == "" || len(entry.Files) > 100 {
		return errors.New("invalid name, identifier, or file count")
	}
	for _, s := range []string{entry.Name, entry.Category, entry.Description, entry.Hint, entry.Notes} {
		if len(s) > 8192 || strings.ContainsRune(s, '\x00') {
			return errors.New("invalid description or display text")
		}
	}
	switch entry.State {
	case "available", "in-progress", "retired":
	default:
		return errors.New("unknown catalogue status")
	}
	if entry.Hidden && entry.State != "retired" {
		return errors.New("only retired plug-ins can be hidden")
	}
	if len(entry.Keywords) > 24 {
		return errors.New("too many search keywords")
	}
	for _, keyword := range entry.Keywords {
		if strings.TrimSpace(keyword) == "" || len(keyword) > 100 || strings.ContainsAny(keyword, "\x00\r\n") {
			return errors.New("invalid search keyword")
		}
	}
	if err := validateLayout(entry); err != nil {
		return err
	}
	if entry.State != "available" && entry.Package == "" && entry.DownloadURL == "" && entry.SHA256 == "" {
		return nil
	}
	if _, ok := mods.CompareVersions(entry.Version, entry.Version); !ok || len(entry.Files) == 0 || !validPackage(entry) {
		return errors.New("invalid version or download information")
	}
	return nil
}

func validateLayout(entry mods.Entry) error {
	mode, expected := nativeSetup(entry.ID)
	if mode == "" && entry.Mode == "" {
		return mods.ValidateEntry(entry)
	}
	if entry.Mode != mode && (entry.Mode != "" || entry.State == "available" || entry.Package != "") {
		return errors.New("incorrect native setup mode")
	}
	files := slices.Clone(entry.Files)
	slices.Sort(files)
	if !slices.Equal(files, expected) && (len(files) > 0 || entry.Package != "") {
		return errors.New("invalid native setup files")
	}
	return nil
}

func nativeSetup(id string) (string, []string) {
	switch id {
	case "ao-sweatbox":
		return "sweatbox", []string{"AO-Sweatbox-Setup.exe"}
	case "aura-intro":
		return "aura", []string{"AuraIntro/AuraIntro.dll", "AuraIntro/AuraStart.exe", "AuraIntro/AuraStart.exe.config", "AuraSetup.exe", "AuraSetup.exe.config"}
	default:
		return "", nil
	}
}

func boundedRead(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("response exceeds size limit")
	}
	return data, err
}
