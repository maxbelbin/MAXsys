package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"maxsys/internal/mods"
)

var documentsFolderID = syscall.GUID{
	Data1: 0xfdd39ad0,
	Data2: 0x238f,
	Data3: 0x46af,
	Data4: [8]byte{0xad, 0xb4, 0x6c, 0x85, 0x48, 0x03, 0x69, 0xc7},
}

func documentsFolder() string {
	var name *uint16
	result, _, _ := shellKnownFolderPath.Call(uintptr(unsafe.Pointer(&documentsFolderID)), 0, 0, uintptr(unsafe.Pointer(&name)))
	if int32(result) >= 0 && name != nil {
		defer coFree.Call(uintptr(unsafe.Pointer(name)))
		count := 0
		for *(*uint16)(unsafe.Add(unsafe.Pointer(name), count*2)) != 0 {
			count++
		}
		return syscall.UTF16ToString(unsafe.Slice(name, count))
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "Documents")
}

type userSettings struct {
	Profile string `json:"profile"`
}

func settingsPath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, "MAXsys", "settings.json"), nil
}

func initialProfile() string {
	if config, err := settingsPath(); err == nil {
		if data, err := os.ReadFile(config); err == nil {
			var settings userSettings
			if json.Unmarshal(data, &settings) == nil && settings.Profile != "" && isProfile(settings.Profile) {
				return settings.Profile
			}
		}
	}
	return profileFromSelection(filepath.Join(documentsFolder(), "vatSys Files", "Profiles"))
}

func isProfile(path string) bool {
	if path == "" || mods.ValidateRoot(path) != nil {
		return false
	}
	info, err := os.Stat(filepath.Join(path, "Profile.xml"))
	return err == nil && info.Mode().IsRegular()
}

func profileFromSelection(path string) string {
	if isProfile(path) {
		return path
	}

	for _, parent := range []string{path, filepath.Join(path, "Profiles")} {
		australia := filepath.Join(parent, "Australia")
		if isProfile(australia) {
			return australia
		}
		children, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, child := range children {
			profile := filepath.Join(parent, child.Name())
			if child.IsDir() && isProfile(profile) {
				return profile
			}
		}
	}
	return ""
}

func saveProfile(profile string) error {
	config, err := settingsPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(config)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(userSettings{Profile: profile})
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeError := file.Write(data)
	closeError := file.Close()
	if err := errors.Join(writeError, closeError); err != nil {
		return err
	}
	return os.Rename(file.Name(), config)
}

type browseInfo struct {
	Owner, Root        uintptr
	DisplayName, Title *uint16
	Flags              uint32
	Callback           uintptr
	State              *uint16
	Image              int32
}

var browseFolderCallback = syscall.NewCallback(func(hwnd uintptr, message uint32, _ uintptr, state uintptr) uintptr {
	if message == 1 && state != 0 { // BFFM_INITIALIZED
		sendMessage.Call(hwnd, 0x0467, 1, state) // BFFM_SETSELECTIONW
	}
	return 0
})

func chooseFolder(hwnd uintptr, current string) string {
	if current == "" {
		current = filepath.Join(documentsFolder(), "vatSys Files", "Profiles")
		if _, err := os.Stat(current); err != nil {
			current = documentsFolder()
		}
	}
	displayName := make([]uint16, 260)
	title := utf16("Choose a vatSys profile folder containing Profile.xml")
	initialFolder := utf16(current)
	info := browseInfo{
		Owner:       hwnd,
		DisplayName: &displayName[0],
		Title:       title,
		Flags:       0x0001 | 0x0040 | 0x0200, // File-system folders, modern style, hide New Folder.
		Callback:    browseFolderCallback,
		State:       initialFolder,
	}
	idList, _, _ := shellBrowseFolder.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(title)
	runtime.KeepAlive(initialFolder)
	runtime.KeepAlive(displayName)
	if idList == 0 {
		return ""
	}
	defer coFree.Call(idList)
	path := make([]uint16, 32768)
	result, _, _ := shellPathFromIDList.Call(idList, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	if result == 0 {
		return ""
	}
	return syscall.UTF16ToString(path)
}

type openFileInfo struct {
	Size                         uint32
	Owner, Instance              uintptr
	Filter, CustomFilter         *uint16
	MaxCustomFilter, FilterIndex uint32
	File                         *uint16
	MaxFile                      uint32
	FileTitle                    *uint16
	MaxFileTitle                 uint32
	InitialDir, Title            *uint16
	Flags                        uint32
	FileOffset, FileExtension    uint16
	DefaultExtension             *uint16
	State, Hook                  uintptr
	Template                     *uint16
	Reserved                     uintptr
	ReservedFlags, FlagsEx       uint32
}

func choosePackage(hwnd uintptr, allowDLL bool) string {
	buffer := make([]uint16, 32768)
	label, pattern := "ZIP archives (*.zip)", "*.zip"
	if allowDLL {
		label, pattern = "vatSys plug-ins (*.zip, *.dll)", "*.zip;*.dll"
	}
	filter := syscall.StringToUTF16(label)
	filter = append(filter, syscall.StringToUTF16(pattern)...)
	filter = append(filter, 0)
	title := utf16("Choose a vatSys plug-in package")
	info := openFileInfo{
		Size:        uint32(unsafe.Sizeof(openFileInfo{})),
		Owner:       hwnd,
		Filter:      &filter[0],
		FilterIndex: 1,
		File:        &buffer[0],
		MaxFile:     uint32(len(buffer)),
		Title:       title,
		Flags:       0x00080000 | 0x00001000 | 0x00000800 | 0x00000008, // Explorer style, existing file and path, preserve working directory.
	}
	result, _, _ := openFileName.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(filter)
	runtime.KeepAlive(title)
	if result == 0 {
		return ""
	}
	return syscall.UTF16ToString(buffer)
}

func vatSysRunning() (bool, error) {
	snapshot, err := syscall.CreateToolhelp32Snapshot(0x00000002, 0)
	if err != nil {
		return false, fmt.Errorf("check Windows processes: %w", err)
	}
	defer syscall.CloseHandle(snapshot)
	entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	for err = syscall.Process32First(snapshot, &entry); err == nil; err = syscall.Process32Next(snapshot, &entry) {
		if strings.EqualFold(syscall.UTF16ToString(entry.ExeFile[:]), "vatSys.exe") {
			return true, nil
		}
	}
	if err != syscall.ERROR_NO_MORE_FILES {
		return false, fmt.Errorf("check Windows processes: %w", err)
	}
	return false, nil
}
