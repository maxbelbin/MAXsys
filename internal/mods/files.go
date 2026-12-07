package mods

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func validTarget(name string) bool {
	return validPath(name) && strings.HasPrefix(name, "Plugins/")
}

func validPath(name string) bool {
	if !fs.ValidPath(name) || name == "." {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !validComponent(part) {
			return false
		}
	}
	return true
}

func validComponent(part string) bool {
	if part == "" || part == "." || part == ".." || strings.TrimRight(part, " .") != part {
		return false
	}
	for _, r := range part {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return false
		}
	}
	device, _, _ := strings.Cut(part, ".")
	device = strings.ToUpper(strings.TrimRight(device, " "))
	switch device {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if suffix, ok := strings.CutPrefix(device, prefix); ok && suffix != "" && strings.Contains("0123456789¹²³", suffix) {
			return false
		}
	}
	return true
}

func checkedPath(root, relative string) (string, error) {
	if !validPath(relative) {
		return "", fmt.Errorf("invalid path %q", relative)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || isLink(info) {
		return "", fmt.Errorf("choose a regular folder for your vatSys profile: %s", root)
	}
	current := root
	parts := strings.Split(relative, "/")
	for index, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		switch {
		case errors.Is(err, os.ErrNotExist):
			continue
		case err != nil:
			return "", err
		case isLink(info):
			return "", fmt.Errorf("MAXsys cannot use a linked file or folder: %s", current)
		case index < len(parts)-1 && !info.IsDir():
			return "", fmt.Errorf("%s is not a folder", current)
		}
	}
	return current, nil
}

func (m Manager) readRegular(relative string) ([]byte, error) {
	filePath, err := checkedPath(m.Root, relative)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filePath)
	}
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readLimited(file, maxFileBytes)
}

func (m Manager) fileDigest(relative string) (string, error) {
	data, err := m.readRegular(relative)
	if err != nil {
		return "", err
	}
	return fileHash(data), nil
}

func (m Manager) writeRegular(relative string, data []byte) error {
	filePath, err := checkedPath(m.Root, relative)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(filePath); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filePath)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(filePath)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.CreateTemp(parent, ".maxsys-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	if err := writeAndClose(stage, data); err != nil {
		return err
	}
	if _, err := checkedPath(m.Root, relative); err != nil {
		return err
	}
	return os.Rename(stage.Name(), filePath)
}

func writeAndClose(file *os.File, data []byte) error {
	written, err := file.Write(data)
	if err == nil && written != len(data) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func (m Manager) deleteRegular(relative string) error {
	filePath, err := checkedPath(m.Root, relative)
	if err != nil {
		return err
	}
	info, err := os.Lstat(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filePath)
	}
	return os.Remove(filePath)
}

func (m Manager) preserveOriginal(hash string, data []byte) error {
	relative := backupPath(hash)
	existing, err := m.fileDigest(relative)
	if err != nil {
		return err
	}
	switch {
	case existing == hash:
		return nil
	case existing != "":
		return errors.New("an existing MAXsys backup is damaged")
	default:
		return m.writeRegular(relative, data)
	}
}

func backupPath(hash string) string {
	return stateDir + "/backups/" + hash
}
