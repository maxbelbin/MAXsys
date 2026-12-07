package ui

import (
	"maxsys/internal/appinfo"
	"maxsys/internal/selfupdate"
)

const (
	wmLauncherDownloading = 0x8004
	wmLauncherComplete    = 0x8005
)

type launcherUpdateResult struct {
	path    string
	cleanup func()
	err     error
}

func (w *window) startLauncherUpdate() {
	if selfupdate.Finish() || !selfupdate.CanUpdate() {
		return
	}
	result := make(chan launcherUpdateResult)
	w.installerUpdate = result
	w.feedback = "Checking for a MAXsys update…"
	w.updateActions()

	ctx, client, hwnd := w.ctx, w.feed, w.hwnd
	go func() {
		update, err := client.CheckLauncher(ctx, appinfo.Version)
		outcome := launcherUpdateResult{err: err}
		if update != nil && err == nil {
			postMessage.Call(hwnd, wmLauncherDownloading, 0, 0)
			outcome.path, outcome.cleanup, outcome.err = client.DownloadLauncher(ctx, *update)
		}
		if posted, _, _ := postMessage.Call(hwnd, wmLauncherComplete, 0, 0); posted != 0 {
			select {
			case result <- outcome:
				return
			case <-ctx.Done():
			}
		}
		if outcome.cleanup != nil {
			outcome.cleanup()
		}
	}()
}

func (w *window) launcherUpdateComplete() {
	if w.installerUpdate == nil {
		return
	}
	result := <-w.installerUpdate
	if result.cleanup != nil {
		defer result.cleanup()
	}
	if result.path != "" && result.err == nil {
		w.feedback = "Installing the MAXsys update…"
		invalidateRect.Call(w.hwnd, 0, 0)
		updateWindow.Call(w.hwnd)
		if result.err = selfupdate.Start(result.path); result.err == nil {
			postMessage.Call(w.hwnd, wmClose, 0, 0)
			return
		}
	}
	w.installerUpdate = nil
	w.feedback = ""
	if result.err != nil {
		w.feedback = "MAXsys update unavailable. You can continue using this version."
	}
	w.updateActions()
}
