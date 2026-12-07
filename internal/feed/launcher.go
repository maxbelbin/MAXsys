package feed

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"maxsys/internal/mods"
)

const (
	launcherURL         = "https://raw.githubusercontent.com/maxbelbin/MAXsys/main/launcher.json"
	launcherReleaseBase = "https://github.com/maxbelbin/MAXsys/releases/download/"
)

// LauncherUpdate describes a verified-source installer release for MAXsys itself.
type LauncherUpdate struct {
	Version     string `json:"version"`
	DownloadURL string `json:"download_url"`
	SHA256      string `json:"sha256"`
}

// CheckLauncher reads the live update feed once at startup. Plug-in catalogue
// updates and offline catalogue loading proceed independently.
func (c *Client) CheckLauncher(ctx context.Context, installed string) (*LauncherUpdate, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, launcherURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Cache-Control", "no-cache")
	response, err := c.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned HTTP %d for the MAXsys update", response.StatusCode)
	}
	data, err := boundedRead(response.Body, 16<<10)
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Schema int `json:"schema"`
		LauncherUpdate
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("read MAXsys update: %w", err)
	}
	update := manifest.LauncherUpdate
	if manifest.Schema != 1 || !validLauncher(update) {
		return nil, fmt.Errorf("invalid MAXsys update metadata")
	}
	if compare, ok := mods.CompareVersions(update.Version, installed); ok && compare > 0 {
		return &update, nil
	}
	return nil, nil
}

func validLauncher(update LauncherUpdate) bool {
	_, ok := mods.CompareVersions(update.Version, update.Version)
	return ok && validSHA256(update.SHA256) && update.DownloadURL == launcherReleaseBase+
		"v"+update.Version+"/MAXsys-Setup-v"+update.Version+".exe"
}

// DownloadLauncher stages a new installer only after its SHA-256 matches the
// live update feed. Its caller owns the temporary file and its cleanup.
func (c *Client) DownloadLauncher(ctx context.Context, update LauncherUpdate) (string, func(), error) {
	if !validLauncher(update) {
		return "", nil, fmt.Errorf("invalid MAXsys installer download")
	}
	stage, err := os.MkdirTemp("", "maxsys-launcher-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(stage) }
	target := filepath.Join(stage, "MAXsys-Setup.exe")
	if err := c.downloadRelease(ctx, update.DownloadURL, "MAXsys Setup", target, update.SHA256); err != nil {
		cleanup()
		return "", nil, err
	}
	return target, cleanup, nil
}
