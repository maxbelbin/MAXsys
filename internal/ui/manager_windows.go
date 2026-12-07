package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync/atomic"
	"unicode"

	"maxsys/internal/external"
	"maxsys/internal/feed"
	"maxsys/internal/mods"
)

var postMessage = user32.NewProc("PostMessageW")

const (
	wmActionComplete  = 0x8001
	wmApplyingPackage = 0x8003
)

const (
	idStatusFilter  = 108
	cbsDropDownList = 0x0003
	cbAddString     = 0x0143
	cbGetCurSel     = 0x0147
	cbSetCurSel     = 0x014e
	cbSetItemHeight = 0x0153
	cbnSelChange    = 1
)

const (
	actionPreparing = iota
	actionApplying
	actionCancelled
)

type modOperation struct {
	name     string
	cancel   context.CancelFunc
	phase    atomic.Uint32
	response chan actionResult
}

type actionResult struct {
	message string
	err     error
}

type window struct {
	hwnd            uintptr
	dpi             int
	controlError    error
	entries         []mods.Entry
	bundled         map[string]mods.Entry
	packages        fs.FS
	ctx             context.Context
	feed            *feed.Client
	feedStatus      string
	stopRefresh     context.CancelFunc
	refreshID       uintptr
	feedResult      chan catalogueResult
	installerUpdate chan launcherUpdateResult
	root            string
	rows            []catalogueRow
	filtered        []int
	searchText      string
	statusFilter    catalogueFilter
	feedback        string
	action          *modOperation
	detailsText     string

	browse, refreshButton, search, statusBox, catalogue uintptr
	install, remove, importZIP, detailsTextBox          uintptr
	graphics                                            graphics
	geometry                                            geometry
}

func (w *window) createControls() error {
	for _, control := range []struct {
		destination  *uintptr
		class, text  string
		style, extra uintptr
		id           uintptr
	}{
		{&w.browse, "BUTTON", "&Browse…", wsTabStop | bsOwnerDraw, 0, idBrowse},
		{&w.refreshButton, "BUTTON", "Re&fresh", wsTabStop | bsOwnerDraw, 0, idRefresh},
		{&w.search, "EDIT", "", wsTabStop | 0x0080, wsExClientEdge, idSearch},
		{&w.statusBox, "COMBOBOX", "Filter by status", wsTabStop | wsVScroll | cbsDropDownList, 0, idStatusFilter},
		{&w.catalogue, "LISTBOX", "", wsTabStop | wsVScroll | wsBorder | lbsNotify | lbsNoIntegral | lbsOwnerDraw | lbsHasStrings, 0, idCatalogue},
		{&w.detailsTextBox, "EDIT", "", wsTabStop | wsVScroll | esMultiline | esAutoVScroll | esReadOnly, 0, idDetails},
		{&w.install, "BUTTON", "&Install", wsTabStop | bsOwnerDraw, 0, idInstall},
		{&w.remove, "BUTTON", "&Remove", wsTabStop | bsOwnerDraw, 0, idRemove},
		{&w.importZIP, "BUTTON", "Import &file…", wsTabStop | bsOwnerDraw, 0, idImport},
	} {
		hwnd, _, err := createWindowEx.Call(control.extra, uintptr(ptr(utf16(control.class))), uintptr(ptr(utf16(control.text))),
			wsChild|wsVisible|control.style, 0, 0, 0, 0, w.hwnd, control.id, 0, 0)
		if hwnd == 0 {
			return fmt.Errorf("create MAXsys %s control: %w", control.class, err)
		}
		*control.destination = hwnd
	}
	sendMessage.Call(w.search, emSetCueBanner, 1, uintptr(ptr(utf16("Search mods"))))
	for _, label := range catalogueFilters {
		sendMessage.Call(w.statusBox, cbAddString, 0, uintptr(ptr(utf16(label))))
	}
	sendMessage.Call(w.statusBox, cbSetCurSel, uintptr(w.statusFilter), 0)
	w.applyControlFonts()
	return nil
}

func (w *window) applyControlFonts() {
	sendMessage.Call(w.search, wmSetFont, w.graphics.normal, 1)
	margin := uintptr(w.scale(8))
	sendMessage.Call(w.search, emSetMargins, 3, margin|(margin<<16))
	sendMessage.Call(w.statusBox, wmSetFont, w.graphics.normal, 1)
	sendMessage.Call(w.statusBox, cbSetItemHeight, ^uintptr(0), uintptr(w.scale(24)))
	sendMessage.Call(w.statusBox, cbSetItemHeight, 0, uintptr(w.scale(24)))
	sendMessage.Call(w.catalogue, wmSetFont, w.graphics.normal, 1)
	sendMessage.Call(w.catalogue, lbSetItemHeight, 0, uintptr(w.scale(58)))
	sendMessage.Call(w.detailsTextBox, wmSetFont, w.graphics.normal, 1)
	sendMessage.Call(w.detailsTextBox, emSetMargins, 3, margin<<16)
}

func (w *window) manager() mods.Manager {
	return mods.Manager{Root: w.root, Packages: w.packages}
}

func (w *window) refresh() {
	selection, _ := w.current()
	manager := w.manager()
	w.rows = make([]catalogueRow, 0, len(w.entries))
	for _, entry := range w.entries {
		row := catalogueRow{entry: entry}
		switch {
		case entry.Mode != "":
			row.status, row.err = external.Status(entry, w.root)
		case w.root != "":
			row.status, row.err = manager.Status(entry)
		case entry.Package == "":
			row.status = mods.StatusUnavailable
		default:
			row.status = "Select profile"
		}
		if row.err != nil {
			row.status = "Check failed"
		}
		w.rows = append(w.rows, row)
	}
	w.updateCatalogue(selection.entry.ID)
}

func (w *window) current() (catalogueRow, bool) {
	selection, _, _ := sendMessage.Call(w.catalogue, lbGetCurSel, 0, 0)
	index := int32(selection)
	if index < 0 || int(index) >= len(w.filtered) {
		return catalogueRow{}, false
	}
	rowIndex := w.filtered[index]
	if rowIndex >= len(w.rows) {
		return catalogueRow{}, false
	}
	return w.rows[rowIndex], true
}

func (w *window) updateCatalogue(selectedID string) {
	filter := strings.Fields(strings.ToLower(w.searchText))
	compactFilter := make([]string, len(filter))
	for i, term := range filter {
		compactFilter[i] = compactSearchTerm(term)
	}
	w.filtered = w.filtered[:0]
	sendMessage.Call(w.catalogue, 0x000b, 0, 0) // WM_SETREDRAW
	sendMessage.Call(w.catalogue, lbResetContent, 0, 0)
	selectedIndex := 0
	for index, row := range w.rows {
		if !row.matchesFilter(w.statusFilter) {
			continue
		}
		status := row.displayStatus()
		text := strings.ToLower(strings.Join([]string{row.entry.Name, row.entry.ID, row.entry.Category, row.entry.Description, status}, " "))
		compact := compactSearchTerm(text)
		matches := true
		for i, term := range filter {
			if !strings.Contains(text, term) && (compactFilter[i] == "" || !strings.Contains(compact, compactFilter[i])) {
				matches = false
				break
			}
		}
		if matches {
			if row.entry.ID == selectedID {
				selectedIndex = len(w.filtered)
			}
			w.filtered = append(w.filtered, index)
			name := row.entry.Name + ", " + row.entry.Category + ", " + status
			sendMessage.Call(w.catalogue, lbAddString, 0, uintptr(ptr(utf16(name))))
		}
	}
	if len(w.filtered) > 0 {
		sendMessage.Call(w.catalogue, lbSetCurSel, uintptr(selectedIndex), 0)
	}
	sendMessage.Call(w.catalogue, 0x000b, 1, 0)
	invalidateRect.Call(w.catalogue, 0, 1)
	w.updateActions()
}

func compactSearchTerm(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, text)
}

func (w *window) updateActions() {
	row, selected := w.current()
	installLabel := "Install"
	switch row.status {
	case mods.StatusInstalled:
		installLabel = "Reinstall"
	case mods.StatusUpdate:
		installLabel = "Update"
	case mods.StatusRepair:
		installLabel = "Repair"
	case mods.StatusExisting:
		installLabel = "Manage install"
	}
	setWindowText.Call(w.install, uintptr(ptr(utf16("&"+installLabel))))
	enable(w.install, selected && w.canAct(idInstall, row))
	enable(w.remove, selected && w.canAct(idRemove, row))
	enable(w.importZIP, selected && w.canAct(idImport, row))
	enable(w.browse, w.profileActionsEnabled())
	enable(w.refreshButton, w.profileActionsEnabled())
	w.updateDetails(row, selected)
	invalidateRect.Call(w.install, 0, 0)
	invalidateRect.Call(w.hwnd, 0, 0)
}

func (w *window) updateDetails(row catalogueRow, selected bool) {
	if !selected {
		displayWindow.Call(w.detailsTextBox, 0) // SW_HIDE
		return
	}
	text := strings.ReplaceAll(strings.ReplaceAll(row.detailBody(), "\r\n", "\n"), "\n", "\r\n")
	if text != w.detailsText {
		w.detailsText = text
		setWindowText.Call(w.detailsTextBox, uintptr(ptr(utf16(text))))
	}
	displayWindow.Call(w.detailsTextBox, 8) // SW_SHOWNA
}

func (w *window) canAct(id uint16, row catalogueRow) bool {
	if !w.profileActionsEnabled() || (w.root == "" && row.entry.Mode == "") {
		return false
	}
	switch id {
	case idInstall:
		return w.stopRefresh == nil && row.canInstall()
	case idRemove:
		return row.canRemove()
	case idImport:
		return w.stopRefresh == nil && row.canImport()
	default:
		return false
	}
}

func (w *window) profileActionsEnabled() bool {
	return w.action == nil && w.installerUpdate == nil
}

func (w *window) command(id, notice uint16) bool {
	switch id {
	case idSearch:
		if notice == enChange {
			w.searchText = windowText(w.search)
			selected, _ := w.current()
			w.updateCatalogue(selected.entry.ID)
		}
	case idStatusFilter:
		if notice == cbnSelChange {
			index, _, _ := sendMessage.Call(w.statusBox, cbGetCurSel, 0, 0)
			if index < uintptr(len(catalogueFilters)) {
				selected, _ := w.current()
				w.statusFilter = catalogueFilter(index)
				w.updateCatalogue(selected.entry.ID)
			}
		}
	case idCatalogue:
		if notice == lbnSelChange {
			w.updateActions()
		}
	case idBrowse:
		if notice == 0 && w.profileActionsEnabled() {
			w.browseProfile()
		}
	case idRefresh:
		if notice == 0 && w.profileActionsEnabled() {
			if w.root == "" || !isProfile(w.root) {
				w.root = initialProfile()
			}
			w.refresh()
			w.startCatalogueRefresh()
		}
	case idInstall, idRemove, idImport:
		if notice == 0 && w.profileActionsEnabled() {
			if row, selected := w.current(); selected {
				w.act(id, row)
			}
		}
	default:
		return false
	}
	return true
}

func (w *window) browseProfile() {
	folder := chooseFolder(w.hwnd, w.root)
	if folder == "" {
		return
	}
	root := profileFromSelection(folder)
	if root == "" {
		box(w.hwnd, "Choose a vatSys profile", "Choose the profile folder that contains Profile.xml. Your Australia profile is usually in Documents → vatSys Files → Profiles → Australia.", 0x30)
		return
	}
	w.root = root
	w.feedback = "Profile selected."
	if err := saveProfile(root); err != nil {
		w.feedback = "Profile selected for this session."
	}
	w.refresh()
}

func (w *window) act(id uint16, row catalogueRow) {
	if !w.canAct(id, row) {
		return
	}
	if err := ensureVatSysClosed(); err != nil {
		box(w.hwnd, "Close vatSys first", err.Error(), 0x30)
		return
	}

	entry := row.entry
	var archive string
	switch id {
	case idInstall:
		if row.status == mods.StatusExisting && entry.Mode == "" {
			confirmed := box(w.hwnd, "Manage existing files", "MAXsys will take over this mod. Any existing files that differ from the package will be backed up and restored if you remove the mod.", 0x0001|0x0020|0x0100)
			if !confirmed {
				return
			}
		}
	case idRemove:
		if entry.Mode == "" && !box(w.hwnd, "Remove "+entry.Name+"?",
			"Remove this mod from the selected vatSys profile? Any files backed up when MAXsys took over this mod will be restored.", 0x0001|0x0020|0x0100) {
			return
		}
	case idImport:
		archive = choosePackage(w.hwnd, row.canChooseDLL())
		if archive == "" || !box(w.hwnd, "Import "+entry.Name+"?",
			fmt.Sprintf("Install the selected file for %s?\n\n%s", entry.Name, filepath.Base(archive)), 0x0001|0x0020|0x0100) {
			return
		}
	}

	manager := w.manager()
	client, hwnd := w.feed, w.hwnd
	original, canRestoreAura := w.bundled[entry.ID]
	ctx, cancel := context.WithCancel(w.ctx)
	operation := &modOperation{name: entry.Name, cancel: cancel, response: make(chan actionResult, 1)}
	w.action = operation
	w.feedback = "Working on " + entry.Name + "…"
	if id == idInstall && entry.DownloadURL != "" {
		w.feedback = "Checking package for " + entry.Name + "…"
	}
	w.updateActions()

	go func() {
		response := func() actionResult {
			if id == idInstall {
				packages, cleanup, err := client.Packages(ctx, entry)
				if err != nil {
					return actionResult{err: fmt.Errorf("Get the package for %s: %w", entry.Name, err)}
				}
				defer cleanup()
				manager.Packages = packages
			}

			// The user may have opened vatSys while MAXsys was checking a package.
			if err := ensureVatSysClosed(); err != nil {
				return actionResult{err: err}
			}
			if !operation.phase.CompareAndSwap(actionPreparing, actionApplying) {
				return actionResult{err: context.Canceled}
			}
			postMessage.Call(hwnd, wmApplyingPackage, 0, 0)
			switch id {
			case idInstall:
				if entry.Mode != "" {
					return actionResult{"Setup closed. Installation status refreshed.", external.Install(entry, manager.Packages)}
				}
				return actionResult{entry.Name + " installed.", manager.Install(entry)}
			case idRemove:
				if entry.Mode == "aura" {
					if !canRestoreAura {
						return actionResult{err: errors.New("the original Aura removal setup is unavailable")}
					}
					return actionResult{"Aura Setup closed. Installation status refreshed.", external.Remove(original, manager.Packages)}
				}
				if entry.Mode != "" {
					return actionResult{"Uninstaller closed. Installation status refreshed.", external.Remove(entry, manager.Packages)}
				}
				return actionResult{entry.Name + " removed.", manager.Remove(entry)}
			case idImport:
				if entry.DownloadURL != "" && (original.Package != entry.Package || original.SHA256 != entry.SHA256) {
					// An imported release does not depend on downloading optional
					// documentation from the catalogue package.
					manager.Packages = nil
				}
				return actionResult{entry.Name + " imported.", manager.Import(entry, archive)}
			default:
				return actionResult{err: errors.New("unknown mod action")}
			}
		}()
		operation.response <- response
		postMessage.Call(hwnd, wmActionComplete, 0, 0)
	}()
}

func ensureVatSysClosed() error {
	running, err := vatSysRunning()
	if err != nil {
		return fmt.Errorf("could not check whether vatSys is closed: %w", err)
	}
	if running {
		return errors.New("Close all vatSys windows before changing mods. Then try again.")
	}
	return nil
}

func (w *window) actionComplete() {
	if w.action == nil {
		return
	}
	operation := w.action
	result := <-operation.response
	operation.cancel()
	w.action = nil
	if operation.phase.Load() == actionCancelled {
		postMessage.Call(w.hwnd, wmClose, 0, 0)
		return
	}
	w.feedback = result.message
	if result.err != nil {
		var cancelled interface{ Cancelled() bool }
		if errors.Is(result.err, context.Canceled) || (errors.As(result.err, &cancelled) && cancelled.Cancelled()) {
			w.feedback = "Change cancelled."
		} else {
			w.feedback = "The change could not be applied."
			box(w.hwnd, "MAXsys", result.err.Error(), 0x30)
		}
	}
	w.refresh()
}

func (w *window) canClose() bool {
	if w.action == nil {
		return true
	}
	if w.action.phase.CompareAndSwap(actionPreparing, actionCancelled) {
		w.feedback = "Cancelling package check…"
		w.updateActions()
		w.action.cancel()
	}
	if w.action.phase.Load() != actionCancelled {
		box(w.hwnd, "MAXsys", "Wait for the current mod change to finish before closing MAXsys.", 0x30)
	}
	return false
}
