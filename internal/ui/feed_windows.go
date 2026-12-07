package ui

import (
	"context"
	"errors"
	"fmt"

	"maxsys/internal/mods"
)

const wmCatalogueComplete = 0x8002

type catalogueResult struct {
	entries []mods.Entry
	err     error
}

func (w *window) startCatalogueRefresh() {
	if w.stopRefresh != nil {
		w.stopRefresh()
	}
	ctx, cancel := context.WithCancel(w.ctx)
	w.stopRefresh = cancel
	w.refreshID++
	refreshID := w.refreshID
	result := make(chan catalogueResult, 1)
	w.feedResult = result
	w.feedStatus = "Checking online catalogue…"
	w.updateActions()

	client, hwnd := w.feed, w.hwnd
	go func() {
		entries, err := client.Refresh(ctx)
		if ctx.Err() != nil {
			return
		}
		result <- catalogueResult{entries: entries, err: err}
		postMessage.Call(hwnd, wmCatalogueComplete, refreshID, 0)
	}()
}

func (w *window) catalogueComplete(refreshID uintptr) {
	if refreshID != w.refreshID || w.feedResult == nil {
		return
	}
	result := <-w.feedResult
	w.feedResult = nil
	w.stopRefresh()
	w.stopRefresh = nil

	switch {
	case result.err == nil:
		w.feedStatus = "Online catalogue current"
		w.entries = result.entries
	case errors.Is(result.err, context.Canceled):
		w.feedStatus = "Saved catalogue"
	default:
		w.feedStatus = "Online check failed · Saved catalogue"
	}
	if w.action != nil {
		w.updateActions()
	} else {
		w.refresh()
	}
}

func (w *window) updateCountLabel() string {
	count := 0
	for _, row := range w.rows {
		if row.entry.Installable() && row.status == mods.StatusUpdate {
			count++
		}
	}
	switch count {
	case 0:
		return ""
	case 1:
		return "1 mod update available"
	default:
		return fmt.Sprintf("%d mod updates available", count)
	}
}
