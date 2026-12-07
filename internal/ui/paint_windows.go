package ui

import (
	"strings"

	"maxsys/internal/appinfo"
	"maxsys/internal/mods"
)

const (
	ink        = 0x1a2840
	muted      = 0x4b5c75
	lightInk   = 0xd1dcef
	navy       = 0x121f35
	canvas     = 0xf3f6fb
	white      = 0xffffff
	border     = 0xcbd5e3
	divider    = 0xe6ecf5
	blue       = 0x164aaf
	deepBlue   = 0x0d357f
	selected   = 0xe8f0ff
	goodBg     = 0xe0f2e9
	goodFg     = 0x145a37
	warnBg     = 0xffefd5
	warnFg     = 0x783e00
	neutralBg  = 0xe9eef5
	neutralFg  = 0x3e5170
	disabledBg = 0xe7ecf4
	disabledFg = 0x63738c
)

type graphics struct {
	title, detail, section, normal, small, strong uintptr
	brushes                                       map[uint32]uintptr
}

type geometry struct {
	width, height                                int
	path, list, details                          rect
	panelLeft, panelTop, panelRight, panelBottom int
}

func colorREF(rgb uint32) uintptr {
	return uintptr((rgb&0x0000ff)<<16 | rgb&0x00ff00 | (rgb&0xff0000)>>16)
}

func (w *window) createGraphics() {
	font := func(size, weight int) uintptr {
		handle, _, _ := createFont.Call(uintptr(-w.scale(size)), 0, 0, 0, uintptr(weight),
			0, 0, 0, 1, 0, 0, 5, 0, uintptr(ptr(utf16("Segoe UI"))))
		return handle
	}
	w.graphics = graphics{
		title:   font(34, 700),
		detail:  font(24, 700),
		section: font(17, 650),
		normal:  font(15, 400),
		small:   font(13, 400),
		strong:  font(14, 600),
		brushes: make(map[uint32]uintptr),
	}
}

func (w *window) destroyGraphics() {
	w.graphics.destroy()
	w.graphics = graphics{}
}

func (g graphics) destroy() {
	for _, object := range []uintptr{g.title, g.detail, g.section, g.normal, g.small, g.strong} {
		if object != 0 {
			deleteObject.Call(object)
		}
	}
	for _, object := range g.brushes {
		deleteObject.Call(object)
	}
}

func (w *window) brush(color uint32) uintptr {
	if brush := w.graphics.brushes[color]; brush != 0 {
		return brush
	}
	brush, _, _ := createSolidBrush.Call(colorREF(color))
	if w.graphics.brushes != nil {
		w.graphics.brushes[color] = brush
	}
	return brush
}

func (w *window) fill(dc uintptr, bounds rect, color uint32) {
	fillRect.Call(dc, uintptr(ptr(&bounds)), w.brush(color))
}

func (w *window) frame(dc uintptr, bounds rect, color, line uint32) {
	w.fill(dc, bounds, line)
	bounds.Left++
	bounds.Right--
	bounds.Top++
	bounds.Bottom--
	w.fill(dc, bounds, color)
}

func drawLabel(dc, font uintptr, color uint32, bounds rect, value string, flags uintptr) {
	if value == "" || bounds.Right <= bounds.Left || bounds.Bottom <= bounds.Top {
		return
	}
	oldFont, _, _ := selectObject.Call(dc, font)
	setTextColor.Call(dc, colorREF(color))
	setBackgroundMode.Call(dc, 1) // TRANSPARENT
	drawText.Call(dc, uintptr(ptr(utf16(value))), ^uintptr(0), uintptr(ptr(&bounds)), flags|dtNoPrefix)
	if oldFont != 0 {
		selectObject.Call(dc, oldFont)
	}
}

func (w *window) layout() {
	var area rect
	getClientRect.Call(w.hwnd, uintptr(ptr(&area)))
	if w.catalogue == 0 || area.Right <= 0 || area.Bottom <= 0 {
		return
	}
	width := int(area.Right) * 96 / w.dpi
	height := int(area.Bottom) * 96 / w.dpi
	if width < minimumClientWidth-2 || height < minimumClientHeight-2 {
		return
	}

	left, right := 26, width-26
	listRight := left + (right-left-20)*44/100
	panelLeft := listRight + 20
	top, bottom := 199, height-51
	w.geometry = geometry{
		width: width, height: height,
		path:      w.rc(left, 111, right, 181),
		list:      w.rc(left, 267, listRight, bottom),
		details:   w.rc(panelLeft, top, right, bottom),
		panelLeft: panelLeft, panelTop: top, panelRight: right, panelBottom: bottom,
	}
	position(w.browse, w.rc(right-195, 128, right-107, 163))
	position(w.refreshButton, w.rc(right-99, 128, right-16, 163))
	position(w.search, w.rc(left, 229, listRight-142, 261))
	position(w.statusBox, w.rc(listRight-134, 229, listRight, 229+216))
	position(w.catalogue, w.geometry.list)
	position(w.detailsTextBox, w.rc(panelLeft+18, top+120, right-14, bottom-70))
	position(w.install, w.rc(panelLeft+17, bottom-53, panelLeft+145, bottom-17))
	position(w.remove, w.rc(panelLeft+153, bottom-53, panelLeft+233, bottom-17))
	position(w.importZIP, w.rc(panelLeft+241, bottom-53, panelLeft+346, bottom-17))
	invalidateRect.Call(w.hwnd, 0, 0)
}

func (w *window) paint() {
	var ps paint
	dc, _, _ := beginPaint.Call(w.hwnd, uintptr(ptr(&ps)))
	if dc == 0 {
		return
	}
	defer endPaint.Call(w.hwnd, uintptr(ptr(&ps)))

	var client rect
	getClientRect.Call(w.hwnd, uintptr(ptr(&client)))
	w.fill(dc, client, canvas)
	g := w.geometry
	if g.width == 0 {
		return
	}
	w.fill(dc, w.rc(0, 0, g.width, 93), navy)
	w.fill(dc, w.rc(0, 93, g.width, 96), blue)
	drawLabel(dc, w.graphics.title, white, w.rc(26, 12, g.width-26, 58), "MAXsys", dtSingleLine|dtVCenter)
	drawLabel(dc, w.graphics.normal, lightInk, w.rc(27, 58, g.width-27, 83), "vatSys Mod Manager", dtSingleLine|dtVCenter)
	drawLabel(dc, w.graphics.strong, white, w.rc(g.width-365, 18, g.width-27, 48), w.feedStatus, dtSingleLine|dtVCenter|dtRight|dtEndEllipsis)
	drawLabel(dc, w.graphics.small, lightInk, w.rc(g.width-365, 46, g.width-27, 70), w.updateCountLabel(), dtSingleLine|dtVCenter|dtRight|dtEndEllipsis)
	drawLabel(dc, w.graphics.small, lightInk, w.rc(g.width-365, 70, g.width-27, 88),
		"v"+appinfo.Version+"  ·  Created by "+appinfo.Author, dtSingleLine|dtVCenter|dtRight|dtEndEllipsis)

	w.frame(dc, g.path, white, border)
	drawLabel(dc, w.graphics.strong, ink, w.rc(42, 120, g.width-230, 144), "vatSys profile", dtSingleLine|dtVCenter)
	profile := w.root
	if profile == "" {
		profile = "Browse to a folder containing Profile.xml"
	}
	drawLabel(dc, w.graphics.small, muted, w.rc(42, 145, g.width-229, 171), profile, dtSingleLine|dtVCenter|dtPathEllipsis)

	drawLabel(dc, w.graphics.section, ink, w.rc(26, 197, g.panelLeft-20, 224), "Mod catalogue", dtSingleLine|dtVCenter)
	w.frame(dc, g.details, white, border)
	w.paintDetails(dc)
	footer := w.feedback
	if footer == "" && w.receiptError != nil {
		footer = "Could not read installed mods for this profile."
	}
	if footer == "" {
		footer = "Close vatSys before changing mods."
	}
	drawLabel(dc, w.graphics.small, muted, w.rc(26, g.height-40, g.width-26, g.height-12), footer, dtSingleLine|dtVCenter|dtEndEllipsis)
}

func (w *window) paintDetails(dc uintptr) {
	g := w.geometry
	left, right := g.panelLeft+18, g.panelRight-18
	top, bottom := g.panelTop, g.panelBottom
	row, found := w.current()
	if !found {
		title := "No matching mods"
		hint := "Try another search or status."
		if w.statusFilter == filterInProgress && strings.TrimSpace(w.searchText) == "" {
			title, hint = "No mods in progress", ""
		} else if w.root == "" && (w.statusFilter == filterInstalled || w.statusFilter == filterUpdates) {
			hint = "Choose a vatSys profile to see its mods."
		}
		drawLabel(dc, w.graphics.detail, ink, w.rc(left, top+17, right, top+53), title, dtSingleLine|dtVCenter)
		drawLabel(dc, w.graphics.normal, muted, w.rc(left, top+64, right, top+90),
			hint, dtSingleLine|dtEndEllipsis)
		return
	}

	drawLabel(dc, w.graphics.strong, blue, w.rc(left, top+14, right, top+36), row.entry.Category, dtSingleLine|dtVCenter|dtEndEllipsis)
	drawLabel(dc, w.graphics.detail, ink, w.rc(left, top+39, right, top+72), row.entry.Name, dtSingleLine|dtVCenter|dtEndEllipsis)
	status := row.displayStatus()
	badgeWidth := 132
	if status == mods.StatusNewer {
		badgeWidth = 170
	}
	statusBg, statusFg := statusColors(status)
	w.fill(dc, w.rc(left, top+82, left+badgeWidth, top+107), statusBg)
	drawLabel(dc, w.graphics.strong, statusFg, w.rc(left+4, top+82, left+badgeWidth-4, top+107), status, dtSingleLine|dtCenter|dtVCenter|dtEndEllipsis)
	version := row.entry.Version
	if version != "" {
		version = "Package " + version
		drawLabel(dc, w.graphics.small, muted, w.rc(left+badgeWidth+10, top+81, right, top+108), version, dtSingleLine|dtVCenter|dtEndEllipsis)
	}
	w.fill(dc, w.rc(left, bottom-64, right, bottom-63), divider)
}

func statusColors(status string) (background, foreground uint32) {
	switch status {
	case mods.StatusInstalled, mods.StatusNewer:
		return goodBg, goodFg
	case mods.StatusAvailable, statusInProgress:
		return selected, deepBlue
	case mods.StatusUpdate, mods.StatusRepair, mods.StatusExisting, "Check failed", statusOtherProfile:
		return warnBg, warnFg
	default:
		return neutralBg, neutralFg
	}
}

func (w *window) paintRow(item *drawItem) {
	i := int32(item.Item)
	bounds := item.Rect
	if i < 0 || int(i) >= len(w.filtered) {
		w.fill(item.DC, bounds, white)
		return
	}
	itemRow := w.rows[w.filtered[i]]
	background := uint32(white)
	if item.State&odsSelected != 0 {
		background = selected
	}
	w.fill(item.DC, bounds, background)
	if item.State&odsSelected != 0 {
		w.fill(item.DC, rect{bounds.Left, bounds.Top, bounds.Left + w.scale(3), bounds.Bottom}, blue)
	}
	w.fill(item.DC, rect{bounds.Left, bounds.Bottom - 1, bounds.Right, bounds.Bottom}, divider)
	badgeWidth := w.scale(116)
	badge := rect{
		bounds.Right - badgeWidth - w.scale(10), bounds.Top + w.scale(17),
		bounds.Right - w.scale(10), bounds.Top + w.scale(41),
	}
	status := itemRow.displayStatus()
	bg, fg := statusColors(status)
	if status == mods.StatusNewer {
		status = "Newer installed"
	}
	w.fill(item.DC, badge, bg)
	drawLabel(item.DC, w.graphics.small, fg, badge, status, dtSingleLine|dtVCenter|dtCenter|dtEndEllipsis)
	name := rect{bounds.Left + w.scale(12), bounds.Top + w.scale(7), badge.Left - w.scale(6), bounds.Top + w.scale(30)}
	drawLabel(item.DC, w.graphics.strong, ink, name, itemRow.entry.Name, dtSingleLine|dtVCenter|dtEndEllipsis)
	group := rect{name.Left, bounds.Top + w.scale(29), name.Right, bounds.Top + w.scale(51)}
	drawLabel(item.DC, w.graphics.small, muted, group, itemRow.entry.Category, dtSingleLine|dtVCenter|dtEndEllipsis)
	if item.State&odsFocus != 0 {
		bounds.Left += w.scale(3)
		bounds.Bottom--
		drawFocusRect.Call(item.DC, uintptr(ptr(&bounds)))
	}
}

func (w *window) paintButton(item *drawItem) {
	disabled := item.State&odsDisabled != 0
	pressed := item.State&odsSelected != 0
	background, foreground, line := uint32(white), uint32(ink), uint32(border)
	switch {
	case disabled:
		background, foreground, line = disabledBg, disabledFg, border
	case item.ID == idInstall && pressed:
		background, foreground, line = deepBlue, white, deepBlue
	case item.ID == idInstall:
		background, foreground, line = blue, white, blue
	case pressed:
		background, line = selected, blue
	}
	w.frame(item.DC, item.Rect, background, line)
	label := strings.ReplaceAll(windowText(item.Window), "&", "")
	drawLabel(item.DC, w.graphics.strong, foreground, item.Rect, label, dtSingleLine|dtVCenter|dtCenter|dtEndEllipsis)
	if item.State&odsFocus != 0 && !disabled {
		focus := item.Rect
		inset := w.scale(4)
		focus.Left += inset
		focus.Top += inset
		focus.Right -= inset
		focus.Bottom -= inset
		drawFocusRect.Call(item.DC, uintptr(ptr(&focus)))
	}
}
