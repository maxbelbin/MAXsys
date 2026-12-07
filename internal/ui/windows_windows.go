// Package ui provides the Windows interface for MAXsys.
package ui

import (
	"context"
	"fmt"
	"io/fs"
	"runtime"
	"syscall"
	"unsafe"

	"maxsys/internal/feed"
	"maxsys/internal/mods"
)

const (
	wmCreate          = 0x0001
	wmDestroy         = 0x0002
	wmClose           = 0x0010
	wmSize            = 0x0005
	wmSetFont         = 0x0030
	wmPaint           = 0x000f
	wmEraseBackground = 0x0014
	wmGetMinMaxInfo   = 0x0024
	wmDrawItem        = 0x002b
	wmCommand         = 0x0111
	wmTimer           = 0x0113
	wmColorStatic     = 0x0138
	wmDPIChanged      = 0x02e0

	minimumClientWidth  = 780
	minimumClientHeight = 530

	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsBorder           = 0x00800000
	wsVScroll          = 0x00200000
	wsTabStop          = 0x00010000
	wsClipChildren     = 0x02000000
	wsOverlappedWindow = 0x00cf0000
	wsExClientEdge     = 0x00000200

	lbAddString     = 0x0180
	lbSetCurSel     = 0x0186
	lbGetCurSel     = 0x0188
	lbResetContent  = 0x0184
	lbSetItemHeight = 0x01a0
	lbsNotify       = 0x0001
	lbsOwnerDraw    = 0x0010
	lbsHasStrings   = 0x0040
	lbsNoIntegral   = 0x0100
	emSetMargins    = 0x00d3
	emSetCueBanner  = 0x1501
	esMultiline     = 0x0004
	esAutoVScroll   = 0x0040
	esReadOnly      = 0x0800
	ctlListBox      = 2
	ctlButton       = 4
	odsSelected     = 0x0001
	odsDisabled     = 0x0004
	odsFocus        = 0x0010
	bsOwnerDraw     = 0x000b
	dtCenter        = 0x0001
	dtRight         = 0x0002
	dtVCenter       = 0x0004
	dtSingleLine    = 0x0020
	dtNoPrefix      = 0x0800
	dtEndEllipsis   = 0x8000
	dtPathEllipsis  = 0x4000
	enChange        = 0x0300
	lbnSelChange    = 1
	idBrowse        = 100
	idRefresh       = 101
	idSearch        = 102
	idCatalogue     = 103
	idInstall       = 104
	idRemove        = 105
	idImport        = 106
	idDetails       = 107
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")

	registerClassEx      = user32.NewProc("RegisterClassExW")
	createWindowEx       = user32.NewProc("CreateWindowExW")
	defWindowProc        = user32.NewProc("DefWindowProcW")
	displayWindow        = user32.NewProc("ShowWindow")
	updateWindow         = user32.NewProc("UpdateWindow")
	setWindowPos         = user32.NewProc("SetWindowPos")
	getMessage           = user32.NewProc("GetMessageW")
	translateMessage     = user32.NewProc("TranslateMessage")
	dispatchMessage      = user32.NewProc("DispatchMessageW")
	isDialogMessage      = user32.NewProc("IsDialogMessageW")
	postQuitMessage      = user32.NewProc("PostQuitMessage")
	getClientRect        = user32.NewProc("GetClientRect")
	getSystemParameters  = user32.NewProc("SystemParametersInfoW")
	beginPaint           = user32.NewProc("BeginPaint")
	endPaint             = user32.NewProc("EndPaint")
	invalidateRect       = user32.NewProc("InvalidateRect")
	fillRect             = user32.NewProc("FillRect")
	drawText             = user32.NewProc("DrawTextW")
	drawFocusRect        = user32.NewProc("DrawFocusRect")
	loadCursor           = user32.NewProc("LoadCursorW")
	loadIcon             = user32.NewProc("LoadIconW")
	sendMessage          = user32.NewProc("SendMessageW")
	getTextLength        = user32.NewProc("GetWindowTextLengthW")
	getWindowText        = user32.NewProc("GetWindowTextW")
	setWindowText        = user32.NewProc("SetWindowTextW")
	enableWindow         = user32.NewProc("EnableWindow")
	moveWindow           = user32.NewProc("MoveWindow")
	messageBox           = user32.NewProc("MessageBoxW")
	getDPIForWindow      = user32.NewProc("GetDpiForWindow")
	getDPIForSystem      = user32.NewProc("GetDpiForSystem")
	setDPIAwareness      = user32.NewProc("SetProcessDpiAwarenessContext")
	setProcessDPIAware   = user32.NewProc("SetProcessDPIAware")
	adjustWindowRect     = user32.NewProc("AdjustWindowRectEx")
	adjustWindowRectDPI  = user32.NewProc("AdjustWindowRectExForDpi")
	createSolidBrush     = gdi32.NewProc("CreateSolidBrush")
	createFont           = gdi32.NewProc("CreateFontW")
	deleteObject         = gdi32.NewProc("DeleteObject")
	selectObject         = gdi32.NewProc("SelectObject")
	setTextColor         = gdi32.NewProc("SetTextColor")
	setBackgroundColor   = gdi32.NewProc("SetBkColor")
	setBackgroundMode    = gdi32.NewProc("SetBkMode")
	getModuleHandle      = kernel32.NewProc("GetModuleHandleW")
	shellKnownFolderPath = shell32.NewProc("SHGetKnownFolderPath")
	shellBrowseFolder    = shell32.NewProc("SHBrowseForFolderW")
	shellPathFromIDList  = shell32.NewProc("SHGetPathFromIDListEx")
	coInitialise         = ole32.NewProc("CoInitializeEx")
	coUninitialise       = ole32.NewProc("CoUninitialize")
	coFree               = ole32.NewProc("CoTaskMemFree")
	openFileName         = comdlg32.NewProc("GetOpenFileNameW")
	maxsysWindowProc     = syscall.NewCallback(windowProc)
	active               *window
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

type message struct {
	Window  uintptr
	Code    uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Point   point
	Private uint32
}

type windowClass struct {
	Size                                     uint32
	Style                                    uint32
	Procedure                                uintptr
	ClassExtra, WindowExtra                  int32
	Instance, Icon, Cursor, Background, Menu uintptr
	Name                                     *uint16
	SmallIcon                                uintptr
}

type paint struct {
	DC       uintptr
	Erase    int32
	Rect     rect
	Restore  int32
	Update   int32
	Reserved [32]byte
}

type minMaxInfo struct {
	Reserved, MaxSize, MaxPosition, MinTrackSize, MaxTrackSize point
}

type drawItem struct {
	Type, ID, Item, Action, State uint32
	Window, DC                    uintptr
	Rect                          rect
	Data                          uintptr
}

func ptr[T any](value *T) unsafe.Pointer { return unsafe.Pointer(value) }

func utf16(value string) *uint16 {
	result, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		return syscall.StringToUTF16Ptr("")
	}
	return result
}

func windowText(hwnd uintptr) string {
	size, _, _ := getTextLength.Call(hwnd)
	buffer := make([]uint16, size+1)
	getWindowText.Call(hwnd, uintptr(ptr(&buffer[0])), uintptr(len(buffer)))
	return syscall.UTF16ToString(buffer)
}

// Run opens the manager and stays on its UI thread until the window closes.
func Run(entries []mods.Entry, packages fs.FS) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if active != nil {
		return fmt.Errorf("another MAXsys window is already running")
	}

	if setDPIAwareness.Find() == nil {
		setDPIAwareness.Call(^uintptr(3)) // Per-monitor DPI awareness v2.
	} else {
		setProcessDPIAware.Call()
	}
	comResult, _, _ := coInitialise.Call(0, 2)
	if int32(comResult) >= 0 {
		defer coUninitialise.Call()
	}

	ctx, closeWindow := context.WithCancel(context.Background())
	defer closeWindow()
	client := feed.New(entries, packages)
	bundled := make(map[string]mods.Entry, len(entries))
	for _, entry := range entries {
		bundled[entry.ID] = entry
	}
	w := &window{entries: client.Initial(), bundled: bundled, packages: packages,
		ctx: ctx, feed: client, dpi: 96, feedStatus: "Saved catalogue"}
	if getDPIForSystem.Find() == nil {
		dpi, _, _ := getDPIForSystem.Call()
		if dpi > 0 {
			w.dpi = int(dpi)
		}
	}
	w.root = initialProfile()
	active = w
	defer func() { active = nil }()
	defer w.destroyGraphics()

	instance, _, _ := getModuleHandle.Call(0)
	className := utf16("MAXsysManagerWindow")
	cursor, _, _ := loadCursor.Call(0, 32512)
	icon, _, _ := loadIcon.Call(instance, 1)
	if icon == 0 {
		icon, _, _ = loadIcon.Call(0, 32512)
	}
	class := windowClass{
		Size:      uint32(unsafe.Sizeof(windowClass{})),
		Style:     0x0001 | 0x0002,
		Procedure: maxsysWindowProc,
		Instance:  instance,
		Icon:      icon,
		SmallIcon: icon,
		Cursor:    cursor,
		Name:      className,
	}
	result, _, err := registerClassEx.Call(uintptr(ptr(&class)))
	runtime.KeepAlive(className)
	if result == 0 && err != syscall.Errno(1410) {
		return fmt.Errorf("register MAXsys window: %w", err)
	}

	bounds := w.initialBounds()
	hwnd, _, err := createWindowEx.Call(0, uintptr(ptr(className)), uintptr(ptr(utf16("MAXsys — vatSys Mod Manager"))),
		wsOverlappedWindow|wsClipChildren, uintptr(bounds.Left), uintptr(bounds.Top),
		uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), 0, 0, instance, 0)
	runtime.KeepAlive(className)
	if hwnd == 0 {
		if w.controlError != nil {
			return w.controlError
		}
		return fmt.Errorf("open MAXsys window: %w", err)
	}
	w.startCatalogueRefresh()
	w.startCataloguePolling()
	w.startLauncherUpdate()
	displayWindow.Call(hwnd, 5) // SW_SHOW
	updateWindow.Call(hwnd)

	for {
		var msg message
		result, _, err := getMessage.Call(uintptr(ptr(&msg)), 0, 0, 0)
		switch int32(result) {
		case 0:
			return nil
		case -1:
			return fmt.Errorf("read MAXsys window events: %w", err)
		}
		handled, _, _ := isDialogMessage.Call(hwnd, uintptr(ptr(&msg)))
		if handled == 0 {
			translateMessage.Call(uintptr(ptr(&msg)))
			dispatchMessage.Call(uintptr(ptr(&msg)))
		}
	}
}

// messageData reads a pointer owned by Windows from an LPARAM for messages that
// document the argument as a pointer. Other LPARAM values are plain integers.
func messageData[T any](parameter uintptr) *T {
	return *(**T)(unsafe.Pointer(&parameter))
}

func windowProc(hwnd, code, wParam, lParam uintptr) uintptr {
	w := active
	if w == nil {
		result, _, _ := defWindowProc.Call(hwnd, code, wParam, lParam)
		return result
	}
	switch code {
	case wmCreate:
		w.hwnd = hwnd
		if getDPIForWindow.Find() == nil {
			dpi, _, _ := getDPIForWindow.Call(hwnd)
			if dpi > 0 {
				w.dpi = int(dpi)
			}
		}
		w.createGraphics()
		if err := w.createControls(); err != nil {
			w.controlError = err
			return ^uintptr(0)
		}
		w.refresh()
		return 0
	case wmClose:
		if !w.canClose() {
			return 0
		}
	case wmLauncherDownloading:
		if w.installerUpdate != nil {
			w.feedback = "Downloading the MAXsys update…"
			invalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmLauncherComplete:
		w.launcherUpdateComplete()
		return 0
	case wmCatalogueComplete:
		w.catalogueComplete(wParam)
		return 0
	case wmTimer:
		if wParam == cataloguePollTimer {
			w.pollCatalogue()
			return 0
		}
	case wmActionComplete:
		w.actionComplete()
		return 0
	case wmApplyingPackage:
		if w.action != nil {
			w.feedback = "Applying changes for " + w.action.name + "…"
			invalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case wmDestroy:
		killCatalogueTimer.Call(hwnd, cataloguePollTimer)
		postQuitMessage.Call(0)
		return 0
	case wmSize:
		w.layout()
		return 0
	case wmEraseBackground:
		return 1
	case wmColorStatic:
		if lParam == w.detailsTextBox {
			setTextColor.Call(wParam, colorREF(ink))
			setBackgroundColor.Call(wParam, colorREF(white))
			return w.brush(white)
		}
	case wmGetMinMaxInfo:
		info := messageData[minMaxInfo](lParam)
		info.MinTrackSize = w.outerSize(minimumClientWidth, minimumClientHeight)
		return 0
	case wmDPIChanged:
		w.dpi = int(uint16(wParam))
		priorGraphics := w.graphics
		w.createGraphics()
		w.applyControlFonts()
		priorGraphics.destroy()
		bounds := messageData[rect](lParam)
		setWindowPos.Call(hwnd, 0, uintptr(bounds.Left), uintptr(bounds.Top),
			uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), 0x0014)
		w.layout()
		return 0
	case wmPaint:
		w.paint()
		return 0
	case wmDrawItem:
		item := messageData[drawItem](lParam)
		switch item.Type {
		case ctlListBox:
			w.paintRow(item)
			return 1
		case ctlButton:
			w.paintButton(item)
			return 1
		}
	case wmCommand:
		if w.command(uint16(wParam), uint16(wParam>>16)) {
			return 0
		}
	}
	result, _, _ := defWindowProc.Call(hwnd, code, wParam, lParam)
	return result
}

func (w *window) scale(value int) int32 { return int32((value*w.dpi + 48) / 96) }

func (w *window) rc(left, top, right, bottom int) rect {
	return rect{w.scale(left), w.scale(top), w.scale(right), w.scale(bottom)}
}

func (w *window) initialBounds() rect {
	size := w.outerSize(1030, 658)
	var work rect
	result, _, _ := getSystemParameters.Call(0x0030, 0, uintptr(ptr(&work)), 0) // SPI_GETWORKAREA
	if result == 0 {
		return rect{Left: -2147483648, Top: -2147483648, Right: -2147483648 + size.X, Bottom: -2147483648 + size.Y}
	}
	limit := w.outerSize(minimumClientWidth, minimumClientHeight)
	maxWidth, maxHeight := work.Right-work.Left, work.Bottom-work.Top
	size.X = max(limit.X, min(size.X, maxWidth-16))
	size.Y = max(limit.Y, min(size.Y, maxHeight-16))
	x := work.Left + max(0, (maxWidth-size.X)/2)
	y := work.Top + max(0, (maxHeight-size.Y)/2)
	return rect{Left: x, Top: y, Right: x + size.X, Bottom: y + size.Y}
}

func (w *window) outerSize(width, height int) point {
	bounds := w.rc(0, 0, width, height)
	if adjustWindowRectDPI.Find() == nil {
		adjustWindowRectDPI.Call(uintptr(ptr(&bounds)), wsOverlappedWindow|wsClipChildren, 0, 0, uintptr(w.dpi))
	} else {
		adjustWindowRect.Call(uintptr(ptr(&bounds)), wsOverlappedWindow|wsClipChildren, 0, 0)
	}
	return point{bounds.Right - bounds.Left, bounds.Bottom - bounds.Top}
}

func box(hwnd uintptr, heading, details string, style uintptr) bool {
	answer, _, _ := messageBox.Call(hwnd, uintptr(ptr(utf16(details))), uintptr(ptr(utf16(heading))), style)
	return answer == 1
}

func position(hwnd uintptr, bounds rect) {
	moveWindow.Call(hwnd, uintptr(bounds.Left), uintptr(bounds.Top),
		uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), 1)
}

func enable(hwnd uintptr, state bool) {
	var enabled uintptr
	if state {
		enabled = 1
	}
	enableWindow.Call(hwnd, enabled)
}
