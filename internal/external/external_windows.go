// Package external hands off modules whose own setups manage Windows and profile settings.
package external

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"maxsys/internal/mods"
)

var installerFiles = map[string][]string{
	"sweatbox": {"AO-Sweatbox-Setup.exe"},
	"aura": {
		"AuraSetup.exe",
		"AuraSetup.exe.config",
		"AuraIntro/AuraIntro.dll",
		"AuraIntro/AuraStart.exe",
		"AuraIntro/AuraStart.exe.config",
	},
}

func Status(entry mods.Entry, profile string) (string, error) {
	root, err := localData()
	if err != nil {
		return "Unavailable", err
	}
	switch entry.Mode {
	case "sweatbox":
		return sweatboxStatus(filepath.Join(root, "AO Sweatbox"), profile, entry.Version)
	case "aura":
		return auraStatus(filepath.Join(root, "vatSys Aura"), profile, entry.Version)
	default:
		return "Unavailable", fmt.Errorf("unknown installer for %s", entry.Name)
	}
}

func Install(entry mods.Entry, packages fs.FS) error {
	files := installerFiles[entry.Mode]
	if len(files) == 0 {
		return fmt.Errorf("unknown installer for %s", entry.Name)
	}
	payload, err := fs.ReadFile(packages, entry.Package)
	if err != nil {
		return err
	}
	archive, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp("", "MAXsys-setup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, path := range files {
		if err := stageFile(archive, stage, path); err != nil {
			return err
		}
	}
	return runInstaller(filepath.Join(stage, files[0]))
}

func Remove(entry mods.Entry, packages fs.FS) error {
	if entry.Mode == "aura" {
		return Install(entry, packages)
	}
	if entry.Mode != "sweatbox" {
		return fmt.Errorf("unknown uninstaller for %s", entry.Name)
	}
	root, err := localData()
	if err != nil {
		return err
	}
	return runInstaller(filepath.Join(root, "AO Sweatbox", "Uninstall.exe"))
}

func localData() (string, error) {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("Windows Local AppData could not be found")
	}
	return root, nil
}

func sweatboxStatus(root, profile, bundleVersion string) (string, error) {
	manifest, err := os.ReadFile(filepath.Join(root, "install.json"))
	if os.IsNotExist(err) {
		return "Available", nil
	}
	if err != nil {
		return "Check failed", err
	}
	var state struct {
		Profiles []struct {
			File    string
			DllHash string
		}
	}
	if err := json.Unmarshal(bytes.TrimPrefix(manifest, []byte{0xef, 0xbb, 0xbf}), &state); err != nil {
		return "Check failed", fmt.Errorf("read AO Sweatbox install record: %w", err)
	}
	if len(state.Profiles) == 0 {
		return "Available", nil
	}
	version, err := os.ReadFile(filepath.Join(root, "active-version.txt"))
	if err != nil || strings.TrimSpace(string(version)) == "" {
		return "Repair needed", nil
	}
	installed, _, _ := strings.Cut(strings.TrimSpace(string(version)), "-")
	status := installedVersionStatus(installed, bundleVersion)
	if profile == "" {
		return status, nil
	}
	selected := filepath.Join(profile, "Profile.xml")
	for _, record := range state.Profiles {
		if !strings.EqualFold(filepath.Clean(record.File), selected) {
			continue
		}
		hash, err := fileSHA256(filepath.Join(profile, "Plugins", "AOSweatbox.dll"))
		if err != nil || !strings.EqualFold(hash, record.DllHash) {
			return "Repair needed", nil
		}
		return status, nil
	}
	if status == mods.StatusNewer {
		return status, nil
	}
	return "Installed elsewhere", nil
}

func auraStatus(root, profile, bundleVersion string) (string, error) {
	files, err := os.ReadDir(filepath.Join(root, "Setup", "files"))
	if os.IsNotExist(err) {
		return "Available", nil
	}
	if err != nil {
		return "Check failed", err
	}
	for _, record := range files {
		if record.IsDir() || !strings.EqualFold(filepath.Ext(record.Name()), ".xml") {
			continue
		}
		launcher := filepath.Join(root, "Launcher", "AuraStart.exe")
		if _, err := os.Stat(launcher); err != nil {
			return "Repair needed", nil
		}
		status := installedVersionStatus(executableVersion(launcher), bundleVersion)
		if profile != "" {
			if _, err := os.Stat(filepath.Join(profile, "Plugins", "AuraIntro", "AuraIntro.dll")); err != nil {
				if status == mods.StatusNewer {
					return status, nil
				}
				return "Installed elsewhere", nil
			}
		}
		return status, nil
	}
	return "Available", nil
}

func installedVersionStatus(installed, available string) string {
	if compared, ok := mods.CompareVersions(installed, available); ok {
		if compared < 0 {
			return mods.StatusUpdate
		}
		if compared > 0 {
			return mods.StatusNewer
		}
	}
	return mods.StatusInstalled
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func stageFile(archive *zip.Reader, stage, name string) error {
	var member *zip.File
	for _, candidate := range archive.File {
		if candidate.Name != name {
			continue
		}
		if member != nil || !candidate.Mode().IsRegular() {
			return fmt.Errorf("invalid installer file %s", name)
		}
		member = candidate
	}
	if member == nil || member.UncompressedSize64 > 64<<20 {
		return fmt.Errorf("invalid installer file %s", name)
	}
	input, err := member.Open()
	if err != nil {
		return err
	}
	defer input.Close()
	path := filepath.Join(stage, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	output, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func runInstaller(path string) error {
	command := exec.Command(path)
	command.Dir = filepath.Dir(path)
	if err := command.Run(); err != nil {
		return fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	return nil
}
