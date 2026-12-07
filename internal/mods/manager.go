package mods

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	StatusAvailable   = "Available"
	StatusInstalled   = "Installed"
	StatusUpdate      = "Update available"
	StatusNewer       = "Newer version installed"
	StatusRepair      = "Repair needed"
	StatusExisting    = "Existing files"
	StatusUnavailable = "Unavailable"
)

const (
	stateDir        = ".maxsys"
	stateFile       = stateDir + "/state.json"
	maxFileBytes    = 128 << 20
	maxPackageBytes = 512 << 20
)

// Entry describes a catalogue item and the files it can lay down in a vatSys profile.
type Entry struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Category       string   `json:"category"`
	Description    string   `json:"description"`
	Version        string   `json:"version"`
	Files          []string `json:"files"`
	Package        string   `json:"package"`
	Hint           string   `json:"hint"`
	Mode           string   `json:"mode,omitempty"`
	State          string   `json:"state,omitempty"`
	Notes          string   `json:"notes,omitempty"`
	Hidden         bool     `json:"hidden,omitempty"`
	Keywords       []string `json:"keywords,omitempty"`
	DownloadURL    string   `json:"download_url,omitempty"`
	SHA256         string   `json:"sha256,omitempty"`
	BaselineSHA256 string   `json:"-"`
}

type Manager struct {
	Root     string
	Packages fs.FS
}

type trackedFile struct {
	Path   string `json:"path"`
	Digest string `json:"sha256"`
	Backup string `json:"backup,omitempty"`
}

type installedMod struct {
	Name          string        `json:"name,omitempty"`
	Version       string        `json:"version"`
	PackageDigest string        `json:"package_sha256,omitempty"`
	Files         []trackedFile `json:"files"`
}

type state map[string]installedMod

// ValidateRoot verifies that the directory is a vatSys profile or installation.
func ValidateRoot(root string) error {
	if root == "" {
		return errors.New("choose your vatSys profile folder")
	}
	markerPath, err := checkedPath(root, "Profile.xml")
	if err != nil {
		return err
	}
	if info, err := os.Lstat(markerPath); err == nil && info.Mode().IsRegular() {
		return nil
	}
	executable, err := checkedPath(root, "vatSys.exe")
	if err != nil {
		return err
	}
	if info, err := os.Lstat(executable); err == nil && info.Mode().IsRegular() {
		return nil
	}
	return errors.New("choose the vatSys profile folder containing Profile.xml")
}

func (m Manager) Status(e Entry) (string, error) {
	if err := checkEntry(e); err != nil {
		return "", err
	}
	current, err := m.readState()
	if err != nil {
		return "", err
	}
	if mod, found := current[e.ID]; found {
		for _, installed := range mod.Files {
			currentHash, err := m.fileDigest(installed.Path)
			if err != nil {
				return "", err
			}
			if currentHash != installed.Digest {
				return StatusRepair, nil
			}
		}
		if e.Package != "" && e.Installable() {
			if releaseWouldDowngrade(mod, e, e.Version) {
				return StatusNewer, nil
			}
			installedDigest := mod.PackageDigest
			if installedDigest == "" && mod.Version == e.Version {
				installedDigest = e.BaselineSHA256
			}
			if mod.Version != e.Version || !sameFileList(mod.Files, e.Files) ||
				(e.SHA256 != "" && installedDigest != "" && installedDigest != e.SHA256) {
				return StatusUpdate, nil
			}
		}
		return StatusInstalled, nil
	}
	for _, target := range e.Files {
		hash, err := m.fileDigest(target)
		if err != nil {
			return "", err
		}
		if hash != "" {
			return StatusExisting, nil
		}
	}
	if e.Package == "" {
		return StatusUnavailable, nil
	}
	return StatusAvailable, nil
}

// Unlisted finds plug-ins that MAXsys manages in the profile but were removed
// from the catalogue. Their receipts still allow the user to remove them.
func (m Manager) Unlisted(entries []Entry) ([]Entry, error) {
	current, err := m.readState()
	if err != nil {
		return nil, err
	}
	listed := make(map[string]bool, len(entries))
	for _, entry := range entries {
		listed[entry.ID] = true
	}
	var unlisted []Entry
	for id, receipt := range current {
		if listed[id] {
			continue
		}
		name := strings.TrimSpace(receipt.Name)
		if name == "" || strings.ContainsRune(name, '\x00') {
			name = id
		}
		files := make([]string, len(receipt.Files))
		for i, file := range receipt.Files {
			files[i] = file.Path
		}
		unlisted = append(unlisted, Entry{
			ID: id, Name: name, Version: receipt.Version, Files: files,
			State: "retired", Hidden: true, Notes: "This plug-in was removed from the catalogue.",
		})
	}
	sort.Slice(unlisted, func(i, j int) bool { return unlisted[i].ID < unlisted[j].ID })
	return unlisted, nil
}

func (m Manager) Install(e Entry) error {
	if err := checkEntry(e); err != nil {
		return err
	}
	if !e.Installable() {
		return errors.New("this mod is unavailable for installation")
	}
	files, err := m.bundledFiles(e)
	if err != nil {
		return err
	}
	return m.install(e, files, e.Version)
}

func (m Manager) bundledFiles(e Entry) (map[string][]byte, error) {
	if e.Package == "" || m.Packages == nil {
		return nil, errors.New("this mod does not have a bundled package")
	}
	info, err := fs.Stat(m.Packages, e.Package)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxPackageBytes {
		return nil, errors.New("package exceeds the size limit")
	}
	data, err := fs.ReadFile(m.Packages, e.Package)
	if err != nil {
		return nil, err
	}
	if e.SHA256 != "" && digest(data) != e.SHA256 {
		return nil, errors.New("this mod package does not match the catalogue checksum")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	return packageFiles(e, archive.File, false)
}

// Import installs a ZIP or DLL supplied by the user for a known catalogue entry.
func (m Manager) Import(e Entry, filename string) error {
	if err := checkEntry(e); err != nil {
		return err
	}
	if !e.Installable() {
		return errors.New("this mod is unavailable for installation")
	}
	if len(e.Files) == 0 {
		return errors.New("this mod does not have a known import layout")
	}
	var files map[string][]byte
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".zip":
		archive, err := zip.OpenReader(filename)
		if err != nil {
			return err
		}
		defer archive.Close()
		files, err = packageFiles(e, archive.File, true)
		if err != nil {
			return err
		}
	case ".dll":
		var err error
		files, err = readImportedDLL(e, filename)
		if err != nil {
			return err
		}
	default:
		return errors.New("select a ZIP or DLL")
	}
	importedFiles, err := m.completeImportedFiles(e, files)
	if err != nil {
		return err
	}
	e.Files = importedFiles
	e.SHA256 = ""
	return m.install(e, files, "Imported")
}

func readImportedDLL(e Entry, filename string) (map[string][]byte, error) {
	var runtimeFiles []string
	for _, target := range e.Files {
		if !isDocumentation(target) {
			runtimeFiles = append(runtimeFiles, target)
		}
	}
	if len(runtimeFiles) != 1 || !strings.EqualFold(path.Base(runtimeFiles[0]), filepath.Base(filename)) {
		return nil, errors.New("select the original ZIP or the matching plug-in DLL")
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := readLimited(file, maxFileBytes)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{runtimeFiles[0]: data}, nil
}

func (m Manager) completeImportedFiles(e Entry, files map[string][]byte) ([]string, error) {
	var bundled map[string][]byte
	available := make([]string, 0, len(e.Files))
	for _, target := range e.Files {
		if _, found := files[target]; found {
			available = append(available, target)
			continue
		}
		if !isDocumentation(target) {
			return nil, fmt.Errorf("package is missing %s", target)
		}
		if e.Package != "" && m.Packages != nil {
			if bundled == nil {
				var err error
				bundled, err = m.bundledFiles(e)
				if err != nil {
					return nil, err
				}
			}
			files[target] = bundled[target]
			available = append(available, target)
		}
	}
	if len(available) == 0 {
		return nil, errors.New("archive has no installable mod files")
	}
	return available, nil
}

func isDocumentation(name string) bool {
	extension := strings.ToLower(path.Ext(name))
	return extension == ".txt" || extension == ".md"
}

func (m Manager) install(e Entry, content map[string][]byte, version string) error {
	return m.change(func(current state) ([]fileChange, error) {
		previous := current[e.ID]
		if releaseWouldDowngrade(previous, e, version) {
			return nil, errors.New("a newer release is already installed for this profile")
		}
		changes, files, err := m.planInstall(e, content, current, previous)
		if err != nil {
			return nil, err
		}
		current[e.ID] = installedMod{Name: e.Name, Version: version, PackageDigest: e.SHA256, Files: files}
		return changes, nil
	})
}

func releaseWouldDowngrade(installed installedMod, entry Entry, version string) bool {
	compared, ok := CompareVersions(installed.Version, version)
	if !ok {
		return false
	}
	if compared != 0 {
		return compared > 0
	}
	// A different offline bundle at the same version can predate a reissued release.
	return entry.DownloadURL == "" && entry.SHA256 != "" && installed.PackageDigest != "" &&
		entry.SHA256 != installed.PackageDigest
}

func (m Manager) planInstall(e Entry, content map[string][]byte, current state, previous installedMod) ([]fileChange, []trackedFile, error) {
	changes := make([]fileChange, 0, len(e.Files))
	files := make([]trackedFile, 0, len(e.Files))
	for _, target := range e.Files {
		if owner := ownerOf(current, e.ID, target); owner != "" {
			return nil, nil, fmt.Errorf("%s already belongs to %s", target, owner)
		}
		existing, err := m.readRegular(target)
		if err != nil {
			return nil, nil, err
		}
		before, after := fileHash(existing), digest(content[target])
		file := trackedFile{Path: target, Digest: after}
		if prior, found := findFile(previous.Files, target); found {
			if before != "" && before != prior.Digest {
				return nil, nil, modifiedError(target)
			}
			file.Backup = prior.Backup
		} else if before != "" && before != after {
			if err := m.preserveOriginal(before, existing); err != nil {
				return nil, nil, err
			}
			file.Backup = before
		}
		files = append(files, file)
		if before != after {
			changes = append(changes, fileChange{Path: target, Before: before, After: after, Data: content[target]})
		}
	}
	for _, prior := range previous.Files {
		if hasPath(e.Files, prior.Path) {
			continue
		}
		change, err := m.planRemoval(prior)
		if err != nil {
			return nil, nil, err
		}
		changes = append(changes, change)
	}
	return changes, files, nil
}

func (m Manager) Remove(e Entry) error {
	if err := checkEntry(e); err != nil {
		return err
	}
	return m.change(func(current state) ([]fileChange, error) {
		previous, found := current[e.ID]
		if !found {
			return nil, errors.New("this mod has not been installed or adopted by MAXsys")
		}
		changes := make([]fileChange, 0, len(previous.Files))
		for _, file := range previous.Files {
			change, err := m.planRemoval(file)
			if err != nil {
				return nil, err
			}
			changes = append(changes, change)
		}
		delete(current, e.ID)
		return changes, nil
	})
}

func (m Manager) planRemoval(file trackedFile) (fileChange, error) {
	before, err := m.fileDigest(file.Path)
	if err != nil {
		return fileChange{}, err
	}
	if before != "" && before != file.Digest {
		return fileChange{}, modifiedError(file.Path)
	}
	change := fileChange{Path: file.Path, Before: before, After: file.Backup}
	if file.Backup != "" {
		change.Data, err = m.readRegular(backupPath(file.Backup))
		if err != nil {
			return fileChange{}, err
		}
		if fileHash(change.Data) != file.Backup {
			return fileChange{}, fmt.Errorf("backup for %s is missing or damaged", file.Path)
		}
	}
	return change, nil
}

func modifiedError(target string) error {
	return fmt.Errorf("%s was changed outside MAXsys. Move the edited file out of the profile, then try again", target)
}

func ownerOf(current state, id, target string) string {
	for owner, installed := range current {
		if owner != id {
			if _, found := findFile(installed.Files, target); found {
				return owner
			}
		}
	}
	return ""
}

func findFile(files []trackedFile, name string) (trackedFile, bool) {
	for _, file := range files {
		if strings.EqualFold(file.Path, name) {
			return file, true
		}
	}
	return trackedFile{}, false
}

func hasPath(paths []string, name string) bool {
	for _, candidate := range paths {
		if strings.EqualFold(candidate, name) {
			return true
		}
	}
	return false
}

func sameFileList(files []trackedFile, paths []string) bool {
	if len(files) != len(paths) {
		return false
	}
	for _, file := range files {
		if !hasPath(paths, file.Path) {
			return false
		}
	}
	return true
}

func fileHash(data []byte) string {
	if data == nil {
		return ""
	}
	return digest(data)
}

func digest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func checkEntry(e Entry) error {
	if !validComponent(e.ID) {
		return errors.New("invalid mod identifier")
	}
	seen := make(map[string]bool, len(e.Files))
	for _, target := range e.Files {
		if !validTarget(target) {
			return fmt.Errorf("invalid mod path %q", target)
		}
		key := strings.ToLower(target)
		if seen[key] {
			return fmt.Errorf("duplicate mod path %q", target)
		}
		seen[key] = true
	}
	if e.Package != "" && (len(e.Files) == 0 || e.Version == "" || !fs.ValidPath(e.Package)) {
		return errors.New("invalid bundled mod package")
	}
	if e.SHA256 != "" && !validDigest(e.SHA256) {
		return errors.New("invalid mod package checksum")
	}
	return nil
}

// ValidateEntry checks an ordinary profile plug-in catalogue entry.
func ValidateEntry(e Entry) error { return checkEntry(e) }

// Installable reports whether the publisher currently offers this plug-in.
func (e Entry) Installable() bool { return !e.Hidden && (e.State == "" || e.State == "available") }

func packageFiles(e Entry, members []*zip.File, importing bool) (map[string][]byte, error) {
	candidates := make(map[string]*zip.File)
	for _, member := range members {
		name := strings.TrimSuffix(member.Name, "/")
		if !validPath(name) {
			return nil, fmt.Errorf("invalid ZIP member %q", member.Name)
		}
		if member.FileInfo().IsDir() {
			continue
		}
		if !member.Mode().IsRegular() {
			return nil, fmt.Errorf("ZIP member %q is not a regular file", member.Name)
		}
		key := strings.ToLower(name)
		if _, found := candidates[key]; found {
			return nil, fmt.Errorf("duplicate ZIP member %q", member.Name)
		}
		candidates[key] = member
	}
	if !importing && len(candidates) != len(e.Files) {
		return nil, errors.New("bundled ZIP does not match its catalogue entry")
	}
	result := make(map[string][]byte, len(e.Files))
	used := make(map[*zip.File]bool)
	total := uint64(0)
	for _, target := range e.Files {
		member, err := matchMember(target, candidates, importing)
		if err != nil {
			return nil, err
		}
		if member == nil {
			if importing && isDocumentation(target) {
				continue
			}
			return nil, fmt.Errorf("ZIP is missing %s", target)
		}
		if used[member] {
			return nil, fmt.Errorf("ZIP member %q matches multiple catalogue files", member.Name)
		}
		used[member] = true
		if member.UncompressedSize64 > maxFileBytes || total+member.UncompressedSize64 > maxPackageBytes {
			return nil, errors.New("package contents exceed the size limit")
		}
		data, err := readMember(member)
		if err != nil {
			return nil, err
		}
		total += uint64(len(data))
		result[target] = data
	}
	return result, nil
}

func matchMember(target string, candidates map[string]*zip.File, importing bool) (*zip.File, error) {
	key := strings.ToLower(target)
	if member := candidates[key]; member != nil {
		return member, nil
	}
	if importing {
		tail := strings.TrimPrefix(key, "plugins/")
		bestScore := 0
		var best *zip.File
		ambiguous := false
		for name, candidate := range candidates {
			score := 0
			switch {
			case name == tail || strings.HasSuffix(name, "/"+tail):
				score = 2
			case path.Base(name) == path.Base(tail):
				score = 1
			}
			if score > bestScore {
				bestScore, best, ambiguous = score, candidate, false
			} else if score != 0 && score == bestScore {
				ambiguous = true
			}
		}
		if ambiguous {
			return nil, fmt.Errorf("ZIP has multiple possible files for %s", target)
		}
		if best != nil {
			return best, nil
		}
	}
	return nil, nil
}

func readMember(member *zip.File) ([]byte, error) {
	reader, err := member.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return readLimited(reader, maxFileBytes)
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("file exceeds the size limit")
	}
	return data, nil
}
