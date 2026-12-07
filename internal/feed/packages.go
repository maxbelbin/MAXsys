package feed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"maxsys/internal/mods"
)

const maxArchiveSize = 128 << 20

// Packages resolves the selected release to checked package bytes. Cached ZIPs
// and offline bundles are only used when they match that release.
func (c *Client) Packages(ctx context.Context, entry mods.Entry) (fs.FS, func(), error) {
	if entry.State != "" && entry.State != "available" {
		return nil, nil, errors.New("this plug-in is unavailable to install")
	}
	if !validID.MatchString(entry.ID) || entry.Package != "packages/"+entry.ID+".zip" {
		return nil, nil, errors.New("this plug-in has no valid package")
	}
	if c.bundleMatches(entry) {
		return c.bundleFiles, func() {}, nil
	}
	if !validPackage(entry) {
		return nil, nil, errors.New("this plug-in has no verified download")
	}

	dir, err := os.MkdirTemp("", "maxsys-package-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, filepath.FromSlash(entry.Package))
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		cleanup()
		return nil, nil, err
	}
	cachedPath := filepath.Join(c.cacheDir, filepath.FromSlash(entry.Package))
	if c.cacheDir != "" && copyCachedPackage(cachedPath, path, entry.SHA256) == nil {
		return os.DirFS(dir), cleanup, nil
	}
	if err := c.downloadRelease(ctx, entry.DownloadURL, entry.Name, path, entry.SHA256); err != nil {
		cleanup()
		return nil, nil, err
	}
	if c.cacheDir != "" {
		cachePackage(path, cachedPath)
	}
	return os.DirFS(dir), cleanup, nil
}

func (c *Client) bundleMatches(entry mods.Entry) bool {
	if c.bundleFiles == nil {
		return false
	}
	for _, original := range c.bundled {
		if original.ID != entry.ID || original.Version != entry.Version || original.Package != entry.Package {
			continue
		}
		if entry.SHA256 == "" {
			return entry.DownloadURL == "" && original.SHA256 == ""
		}
		if original.SHA256 != "" {
			return original.SHA256 == entry.SHA256
		}
		originalFile, err := c.bundleFiles.Open(entry.Package)
		if err != nil {
			return false
		}
		defer originalFile.Close()
		return verifyCopy(io.Discard, originalFile, entry.SHA256) == nil
	}
	return false
}

func copyCachedPackage(cachedPath, target, expected string) error {
	file, err := os.Open(cachedPath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxArchiveSize {
		return errors.New("invalid cached package")
	}
	return stagePackage(target, file, expected)
}

func cachePackage(source, destination string) {
	file, err := os.Open(source)
	if err != nil {
		return
	}
	defer file.Close()
	_ = writeFile(destination, file)
}

func (c *Client) downloadRelease(ctx context.Context, downloadURL, assetName, target, checksum string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub returned HTTP %d downloading %s", response.StatusCode, assetName)
	}
	if response.ContentLength > maxArchiveSize {
		return errors.New("plug-in archive exceeds the download size limit")
	}
	return stagePackage(target, response.Body, checksum)
}

func stagePackage(target string, source io.Reader, expected string) error {
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = errors.Join(verifyCopy(file, source, expected), file.Close())
	if err != nil {
		_ = os.Remove(target)
	}
	return err
}

func verifyCopy(target io.Writer, source io.Reader, expected string) error {
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(target, hash), io.LimitReader(source, maxArchiveSize+1))
	if err != nil {
		return err
	}
	if size > maxArchiveSize {
		return errors.New("plug-in archive exceeds the download size limit")
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return errors.New("plug-in archive SHA-256 does not match the catalogue")
	}
	return nil
}

func writeFile(path string, source io.Reader) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "maxsys-cache-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = io.Copy(file, source)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func validSHA256(value string) bool {
	if len(value) != sha256.Size*2 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validPackage(entry mods.Entry) bool {
	if !validSHA256(entry.SHA256) || entry.Package != "packages/"+entry.ID+".zip" {
		return false
	}
	if len(entry.DownloadURL) > 512 {
		return false
	}
	link, err := url.Parse(entry.DownloadURL)
	if err != nil || !secureURL(link) || link.RawQuery != "" || link.ForceQuery || link.RawPath != "" {
		return false
	}
	name := entry.ID + ".zip"
	switch link.Hostname() {
	case "raw.githubusercontent.com":
		return link.Path == "/maxbelbin/MAXsys/main/packages/"+name
	case "github.com":
		suffix, ok := strings.CutPrefix(link.Path, "/maxbelbin/MAXsys/releases/download/")
		tag, asset, found := strings.Cut(suffix, "/")
		return ok && found && asset == name && validTag(tag)
	}
	return false
}

func validTag(tag string) bool {
	if tag == "" || len(tag) > 100 || tag == "." || tag == ".." {
		return false
	}
	for _, r := range tag {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || strings.ContainsRune("-._", r) {
			continue
		}
		return false
	}
	return true
}

func secureURL(link *url.URL) bool {
	return link.Scheme == "https" && link.User == nil && link.Fragment == "" && link.Port() == "" && link.Opaque == ""
}

func checkRedirect(request *http.Request, via []*http.Request) error {
	if len(via) > 4 || !secureURL(request.URL) {
		return errors.New("MAXsys download redirected to an unapproved address")
	}
	if via[0].URL.Hostname() == "github.com" {
		switch request.URL.Hostname() {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
			return nil
		}
	}
	return errors.New("MAXsys download redirected to an unapproved address")
}
