package external

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	versionDLL         = syscall.NewLazyDLL("version.dll")
	getVersionInfoSize = versionDLL.NewProc("GetFileVersionInfoSizeW")
	getVersionInfo     = versionDLL.NewProc("GetFileVersionInfoW")
	queryVersionValue  = versionDLL.NewProc("VerQueryValueW")
)

type fixedFileVersion struct {
	signature, structVersion, fileVersionMS, fileVersionLS uint32
}

func executableVersion(path string) string {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	size, _, _ := getVersionInfoSize.Call(uintptr(unsafe.Pointer(name)), 0)
	if size == 0 || size > 1<<20 {
		return ""
	}
	data := make([]byte, size)
	ok, _, _ := getVersionInfo.Call(uintptr(unsafe.Pointer(name)), 0, size, uintptr(unsafe.Pointer(&data[0])))
	if ok == 0 {
		return ""
	}
	root := [2]uint16{'\\', 0}
	var info *fixedFileVersion
	var length uint32
	ok, _, _ = queryVersionValue.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&root[0])),
		uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&length)))
	if ok == 0 || info == nil || uintptr(length) < unsafe.Sizeof(*info) || info.signature != 0xfeef04bd {
		return ""
	}
	version := fmt.Sprintf("%d.%d.%d", info.fileVersionMS>>16, uint16(info.fileVersionMS), info.fileVersionLS>>16)
	runtime.KeepAlive(data)
	return version
}
