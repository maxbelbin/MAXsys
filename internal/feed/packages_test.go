package feed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"maxsys/internal/mods"
)

func archiveDigest(body string) string {
	digest := sha256.Sum256([]byte(body))
	return hex.EncodeToString(digest[:])
}

func TestOfflineBundleOnlyMatchesExactRelease(t *testing.T) {
	original := exampleEntry("test", "1.0.0", "original")
	bundle := fstest.MapFS{original.Package: {Data: []byte("original")}}
	client := newClient([]mods.Entry{original}, bundle, "", responseFunc(func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("offline")
	}))
	files, cleanup, err := client.Packages(context.Background(), original)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if data, err := fs.ReadFile(files, original.Package); err != nil || string(data) != "original" {
		t.Fatalf("bundled archive = %q, %v", data, err)
	}
	for _, release := range []mods.Entry{exampleEntry("test", "1.0.0", "changed"), exampleEntry("test", "1.1.0", "newer")} {
		if _, _, err := client.Packages(context.Background(), release); err == nil {
			t.Fatalf("returned different bundled bytes for %s %s", release.Version, release.SHA256)
		}
	}
}

func TestVerifiedDownloadCacheSurvivesOfflineAndRejectsCorruption(t *testing.T) {
	entry := exampleEntry("test", "1.0.0", "downloaded bytes")
	calls := 0
	client := newClient(nil, nil, t.TempDir(), responseFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != entry.DownloadURL {
			t.Fatalf("wrong package URL %s", r.URL)
		}
		switch calls {
		case 1:
			return httpReply(http.StatusOK, "wrong downloaded bytes"), nil
		case 2:
			return httpReply(http.StatusOK, "downloaded bytes"), nil
		default:
			return nil, fmt.Errorf("offline")
		}
	}))
	if _, _, err := client.Packages(context.Background(), entry); err == nil {
		t.Fatal("accepted mismatched download")
	}
	for i := 0; i < 2; i++ {
		files, cleanup, err := client.Packages(context.Background(), entry)
		if err != nil {
			t.Fatal(err)
		}
		data, err := fs.ReadFile(files, entry.Package)
		cleanup()
		if err != nil || string(data) != "downloaded bytes" {
			t.Fatalf("resolved archive = %q, %v", data, err)
		}
	}
	if calls != 2 {
		t.Fatalf("cached archive fetched again, %d requests", calls)
	}
	cached := filepath.Join(client.cacheDir, filepath.FromSlash(entry.Package))
	if err := os.WriteFile(cached, []byte("tampered cache"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Packages(context.Background(), entry); err == nil {
		t.Fatal("accepted mismatched cached bytes")
	}
}

func TestRedirectOnlyAllowsGitHubReleaseAssets(t *testing.T) {
	entry := exampleEntry("test", "1.0.0", "downloaded bytes")
	for _, allowed := range []bool{false, true} {
		t.Run(fmt.Sprintf("permitted=%v", allowed), func(t *testing.T) {
			location := "https://example.com/test.zip"
			if allowed {
				location = "https://release-assets.githubusercontent.com/assets/file?signature=mock"
			}
			client := newClient(nil, nil, "", responseFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == entry.DownloadURL {
					response := httpReply(http.StatusFound, "")
					response.Header.Set("Location", location)
					return response, nil
				}
				if !allowed || r.URL.String() != location {
					t.Fatalf("unexpected redirect request %s", r.URL)
				}
				return httpReply(http.StatusOK, "downloaded bytes"), nil
			}))
			_, cleanup, err := client.Packages(context.Background(), entry)
			if cleanup != nil {
				cleanup()
			}
			if (err == nil) != allowed {
				t.Fatalf("redirect allowed=%v, error=%v", allowed, err)
			}
		})
	}
}
