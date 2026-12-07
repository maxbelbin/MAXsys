package feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

func exampleLauncher(version, content string) LauncherUpdate {
	return LauncherUpdate{
		Version: version, SHA256: archiveDigest(content),
		DownloadURL: launcherReleaseBase + "v" + version + "/MAXsys-Setup-v" + version + ".exe",
	}
}

func launcherReply(t *testing.T, schema int, update LauncherUpdate) *http.Response {
	t.Helper()
	data, err := json.Marshal(struct {
		Schema int `json:"schema"`
		LauncherUpdate
	}{schema, update})
	if err != nil {
		t.Fatal(err)
	}
	return httpReply(http.StatusOK, string(data))
}

func TestLauncherOnlyOffersNewerValidReleases(t *testing.T) {
	good := exampleLauncher("1.12.0", "installer")
	wrongRepo := good
	wrongRepo.DownloadURL = strings.Replace(wrongRepo.DownloadURL, "maxbelbin", "another-owner", 1)
	wrongTag := good
	wrongTag.DownloadURL = strings.Replace(wrongTag.DownloadURL, "/v1.12.0/", "/v1.11.0/", 1)
	badHash := good
	badHash.SHA256 = "abc"
	for _, tc := range []struct {
		name, installed string
		update          LauncherUpdate
		schema          int
		offer, invalid  bool
	}{
		{"newer", "1.9.0", good, 1, true, false},
		{"same", "1.12.0", good, 1, false, false},
		{"older", "1.13.0", good, 1, false, false},
		{"other repository", "1.9.0", wrongRepo, 1, false, true},
		{"other tag", "1.9.0", wrongTag, 1, false, true},
		{"checksum required", "1.9.0", badHash, 1, false, true},
		{"unsupported schema", "1.9.0", good, 2, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newClient(nil, nil, t.TempDir(), responseFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != launcherURL || r.Header.Get("Cache-Control") != "no-cache" {
					t.Fatalf("unexpected startup request: %s", r.URL)
				}
				return launcherReply(t, tc.schema, tc.update), nil
			}))
			update, err := client.CheckLauncher(context.Background(), tc.installed)
			if (err != nil) != tc.invalid || (update != nil) != tc.offer {
				t.Fatalf("check update = %+v, %v", update, err)
			}
		})
	}
}

func TestLauncherDownloadVerifiesChecksum(t *testing.T) {
	for _, valid := range []bool{true, false} {
		const content = "test installer"
		update := exampleLauncher("1.3.0", content)
		if !valid {
			update.SHA256 = archiveDigest("another installer")
		}
		client := newClient(nil, nil, "", responseFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != update.DownloadURL {
				t.Fatalf("unexpected installer download: %s", r.URL)
			}
			return httpReply(http.StatusOK, content), nil
		}))
		path, cleanup, err := client.DownloadLauncher(context.Background(), update)
		if !valid {
			if err == nil || path != "" || cleanup != nil {
				t.Fatal("checksum mismatch produced an installer")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		actual, err := os.ReadFile(path)
		cleanup()
		if err != nil || string(actual) != content {
			t.Fatalf("staged installer = %q, %v", actual, err)
		}
		if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("staged file still present: %v", err)
		}
	}
}
