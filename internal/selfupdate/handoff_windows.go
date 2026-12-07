// Package selfupdate hands a verified MAXsys installer to Windows.
package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\MAXsys`
	setupName    = "MAXsys-Setup.exe"
	finishArg    = "--maxsys-update-attempted"
	maxSetupSize = 256 << 20
)

// CanUpdate reports whether this executable is the app registered by MAXsys Setup.
func CanUpdate() bool { return checkInstall() == nil }

func checkInstall() error {
	running, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(running), "MAXsys.exe") {
		return errors.New("run the latest MAXsys installer to update this copy")
	}
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, utf16(uninstallKey), 0, syscall.KEY_QUERY_VALUE, &key); err != nil {
		return errors.New("run the latest MAXsys installer to update this copy")
	}
	defer syscall.RegCloseKey(key)

	var value [32768]uint16
	size := uint32(unsafe.Sizeof(value))
	var kind uint32
	err = syscall.RegQueryValueEx(key, utf16("InstallLocation"), nil, &kind, (*byte)(unsafe.Pointer(&value[0])), &size)
	folder := syscall.UTF16ToString(value[:])
	if err != nil || kind != syscall.REG_SZ || !filepath.IsAbs(folder) {
		return errors.New("run the latest MAXsys installer to update this copy")
	}
	registeredFolder, err := os.Stat(folder)
	if err != nil || !registeredFolder.IsDir() {
		return errors.New("run the latest MAXsys installer to repair this copy")
	}
	runningFolder, err := os.Stat(filepath.Dir(running))
	if err != nil || !os.SameFile(runningFolder, registeredFolder) {
		return errors.New("run the latest MAXsys installer to update this copy")
	}
	registered, err := os.Stat(filepath.Join(folder, "MAXsys.exe"))
	if err != nil || !registered.Mode().IsRegular() {
		return errors.New("run the latest MAXsys installer to repair this copy")
	}
	current, err := os.Stat(running)
	if err != nil || !os.SameFile(current, registered) {
		return errors.New("run the latest MAXsys installer to update this copy")
	}
	_, err = stageRoot()
	return err
}

func utf16(value string) *uint16 {
	ptr, _ := syscall.UTF16PtrFromString(value)
	return ptr
}

func stageRoot() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(local) {
		return "", errors.New("MAXsys could not find Local AppData")
	}
	return filepath.Join(local, "MAXsys", "Updates"), nil
}

// Start stages an installer whose SHA-256 has already been verified by the
// caller. The app should quit promptly after a successful handoff.
func Start(installer string) error {
	if err := checkInstall(); err != nil {
		return err
	}
	if !filepath.IsAbs(installer) || !strings.EqualFold(filepath.Ext(installer), ".exe") {
		return errors.New("invalid MAXsys update installer path")
	}
	info, err := os.Lstat(installer)
	if err != nil {
		return fmt.Errorf("open the verified MAXsys installer: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxSetupSize {
		return errors.New("invalid MAXsys update installer")
	}

	root, err := stageRoot()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return fmt.Errorf("create MAXsys update folder: %w", err)
	}
	if !plainFolder(filepath.Dir(root)) || !plainFolder(root) {
		return errors.New("MAXsys cannot stage updates in a linked folder")
	}
	stage, err := os.MkdirTemp(root, "stage-")
	if err != nil {
		return fmt.Errorf("stage the MAXsys update: %w", err)
	}
	target := filepath.Join(stage, setupName)
	handoff := false
	defer func() {
		if !handoff {
			_ = os.Remove(target)
			_ = os.Remove(stage)
		}
	}()
	if err := copyInstaller(installer, target, info.Size()); err != nil {
		return fmt.Errorf("stage the MAXsys update: %w", err)
	}
	process := exec.Command(target, "/S", "/MAXSYSUPDATE="+strconv.Itoa(os.Getpid()))
	process.Dir = stage
	if err := process.Start(); err != nil {
		return fmt.Errorf("launch the MAXsys update: %w", err)
	}
	handoff = true
	_ = process.Process.Release()
	return nil
}

func copyInstaller(source, target string, size int64) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	count, copyErr := io.Copy(out, io.LimitReader(in, size+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		return errors.Join(copyErr, closeErr)
	}
	if count != size {
		return errors.New("installer size changed before setup started")
	}
	return nil
}

// Finish handles the update restart. It cleans the setup used for the handoff
// and skips a repeated automatic attempt during this application launch.
func Finish() bool {
	root, err := stageRoot()
	if err != nil {
		return false
	}
	if len(os.Args) != 3 || os.Args[1] != finishArg {
		go removeAbandonedStages(root)
		return false
	}
	if !isStageInstaller(root, os.Args[2]) {
		return false
	}
	go removeStage(os.Args[2])
	return true
}

func isStageInstaller(root, path string) bool {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Base(path), setupName) {
		return false
	}
	stage := filepath.Dir(path)
	if !strings.EqualFold(filepath.Dir(stage), root) {
		return false
	}
	suffix, ok := strings.CutPrefix(filepath.Base(stage), "stage-")
	if !ok || suffix == "" {
		return false
	}
	for _, digit := range suffix {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	// Never clean files reached through a junction or symlink.
	for _, folder := range []string{filepath.Dir(root), root, stage} {
		if !plainFolder(folder) {
			return false
		}
	}
	return true
}

func plainFolder(folder string) bool {
	info, err := os.Lstat(folder)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	attrs, err := syscall.GetFileAttributes(utf16(folder))
	return err == nil && attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func removeAbandonedStages(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	before := time.Now().Add(-24 * time.Hour)
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(before) {
			continue
		}
		folder := filepath.Join(root, entry.Name())
		setup := filepath.Join(folder, setupName)
		if isStageInstaller(root, setup) {
			_ = os.Remove(setup)
			_ = os.Remove(folder)
		}
	}
}

func removeStage(setup string) {
	// NSIS starts MAXsys just before it exits and releases its file handle.
	for i := 0; i < 30; i++ {
		if err := os.Remove(setup); err == nil || errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(filepath.Dir(setup))
			return
		}
		time.Sleep(time.Second)
	}
}
