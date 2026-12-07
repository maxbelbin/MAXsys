package mods

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	lockPath     = stateDir + "/lock"
	journalPath  = stateDir + "/transaction.json"
	snapshotsDir = stateDir + "/transaction"
)

type fileChange struct {
	Path   string `json:"path"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Data   []byte `json:"-"`
}

func (m Manager) readState() (state, error) {
	raw, err := m.readRegular(stateFile)
	if err != nil {
		return nil, err
	}
	current := make(state)
	if raw == nil {
		return current, nil
	}
	if err := json.Unmarshal(raw, &current); err != nil {
		return nil, fmt.Errorf("read MAXsys profile state: %w", err)
	}
	if current == nil {
		return nil, errors.New("MAXsys profile state is empty")
	}
	paths := make(map[string]bool)
	for id, mod := range current {
		if !validComponent(id) || mod.Version == "" || len(mod.Files) == 0 || !optionalDigest(mod.PackageDigest) {
			return nil, errors.New("MAXsys profile state contains an invalid mod")
		}
		for _, file := range mod.Files {
			key := strings.ToLower(file.Path)
			if !validTarget(file.Path) || paths[key] || !validDigest(file.Digest) || !optionalDigest(file.Backup) {
				return nil, fmt.Errorf("MAXsys profile state contains an invalid file: %s", file.Path)
			}
			paths[key] = true
		}
	}
	return current, nil
}

func (m Manager) change(prepare func(state) ([]fileChange, error)) error {
	if err := ValidateRoot(m.Root); err != nil {
		return err
	}
	lock, err := m.lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := m.recoverTransaction(); err != nil {
		return fmt.Errorf("finish previous MAXsys operation: %w", err)
	}
	current, err := m.readState()
	if err != nil {
		return err
	}
	backups := backupHashes(current)
	changes, err := prepare(current)
	if err != nil {
		return err
	}
	baseline, err := m.fileDigest(stateFile)
	if err != nil {
		return err
	}
	next, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	changes = append(changes, fileChange{Path: stateFile, Before: baseline, After: digest(next), Data: next})
	if err := m.applyTransaction(changes); err != nil {
		return err
	}
	remaining := backupHashes(current)
	for hash := range backups {
		if !remaining[hash] {
			_ = m.deleteRegular(backupPath(hash))
		}
	}
	return nil
}

func backupHashes(current state) map[string]bool {
	result := make(map[string]bool)
	for _, mod := range current {
		for _, file := range mod.Files {
			if file.Backup != "" {
				result[file.Backup] = true
			}
		}
	}
	return result
}

func (m Manager) lock() (*os.File, error) {
	filename, err := checkedPath(m.Root, lockPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
		return nil, err
	}
	info, err := os.Lstat(filename)
	if err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("MAXsys lock is not a regular file")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func (m Manager) applyTransaction(prepared []fileChange) error {
	changes := make([]fileChange, 0, len(prepared))
	for _, item := range prepared {
		if item.Before == item.After {
			continue
		}
		data, err := m.readRegular(item.Path)
		if err != nil {
			return err
		}
		if fileHash(data) != item.Before {
			return modifiedError(item.Path)
		}
		if data != nil {
			if err := m.writeRegular(snapshotPath(len(changes)), data); err != nil {
				return err
			}
		}
		changes = append(changes, item)
	}
	if len(changes) == 0 {
		return nil
	}
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	if err := m.writeRegular(journalPath, data); err != nil {
		return err
	}
	for _, item := range changes {
		if err := m.applyFile(item); err != nil {
			return errors.Join(err, m.recoverTransaction())
		}
	}
	if err := m.deleteRegular(journalPath); err != nil {
		return errors.Join(err, m.recoverTransaction())
	}
	m.cleanSnapshots(changes)
	return nil
}

func (m Manager) applyFile(item fileChange) error {
	current, err := m.fileDigest(item.Path)
	if err != nil {
		return err
	}
	if current != item.Before {
		return modifiedError(item.Path)
	}
	if item.After == "" {
		return m.deleteRegular(item.Path)
	}
	return m.writeRegular(item.Path, item.Data)
}

func (m Manager) recoverTransaction() error {
	data, err := m.readRegular(journalPath)
	if err != nil || data == nil {
		return err
	}
	var changes []fileChange
	if err := json.Unmarshal(data, &changes); err != nil {
		return fmt.Errorf("read MAXsys transaction: %w", err)
	}
	seen := make(map[string]bool)
	for _, item := range changes {
		key := strings.ToLower(item.Path)
		if (!validTarget(item.Path) && item.Path != stateFile) || seen[key] || !optionalDigest(item.Before) || !optionalDigest(item.After) || item.Before == item.After {
			return errors.New("MAXsys transaction contains an invalid file")
		}
		seen[key] = true
	}
	var problems []error
	for index := len(changes) - 1; index >= 0; index-- {
		if err := m.rollbackFile(changes[index], index); err != nil {
			problems = append(problems, err)
		}
	}
	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	if err := m.deleteRegular(journalPath); err != nil {
		return err
	}
	m.cleanSnapshots(changes)
	return nil
}

func (m Manager) rollbackFile(item fileChange, index int) error {
	current, err := m.fileDigest(item.Path)
	if err != nil {
		return err
	}
	if current == item.Before {
		return nil
	}
	if current != item.After {
		return modifiedError(item.Path)
	}
	if item.Before == "" {
		return m.deleteRegular(item.Path)
	}
	data, err := m.readRegular(snapshotPath(index))
	if err != nil {
		return err
	}
	if fileHash(data) != item.Before {
		return fmt.Errorf("recovery copy for %s is missing or damaged", item.Path)
	}
	return m.writeRegular(item.Path, data)
}

func (m Manager) cleanSnapshots(changes []fileChange) {
	for index := range changes {
		_ = m.deleteRegular(snapshotPath(index))
	}
}

func snapshotPath(index int) string {
	return snapshotsDir + "/" + strconv.Itoa(index)
}

func validDigest(hash string) bool {
	if len(hash) != 64 || strings.ToLower(hash) != hash {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

func optionalDigest(hash string) bool {
	return hash == "" || validDigest(hash)
}
