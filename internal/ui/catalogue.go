package ui

import (
	"path"
	"strings"
	"unicode"

	"maxsys/internal/mods"
)

const (
	statusOtherProfile = "Installed elsewhere"
	statusRetired      = "Retired"
	statusInProgress   = "In progress"
)

type catalogueRow struct {
	entry  mods.Entry
	status string
	err    error
}

type catalogueFilter uint8

const (
	filterAll catalogueFilter = iota
	filterInstalled
	filterAvailable
	filterUpdates
	filterInProgress
	filterRetired
	filterNeedsAttention
)

var catalogueFilters = [...]string{
	filterAll:            "All statuses",
	filterInstalled:      "Installed",
	filterAvailable:      "Available",
	filterUpdates:        "Updates",
	filterInProgress:     "In progress",
	filterRetired:        "Retired",
	filterNeedsAttention: "Needs attention",
}

func (row catalogueRow) matchesFilter(filter catalogueFilter) bool {
	if row.entry.Hidden && !row.canRemove() {
		return false
	}
	switch filter {
	case filterInstalled:
		return row.canRemove()
	case filterAvailable:
		return row.canInstall() && (row.status == mods.StatusAvailable || row.status == "Select profile")
	case filterUpdates:
		return row.status == mods.StatusUpdate && row.canInstall()
	case filterInProgress:
		return row.entry.State == "in-progress"
	case filterRetired:
		return row.entry.State == "retired"
	case filterNeedsAttention:
		return row.err != nil || row.status == mods.StatusRepair || row.status == mods.StatusExisting
	default:
		return true
	}
}

type catalogueSearchTerm struct {
	text, compact string
}

func catalogueSearchTerms(query string) []catalogueSearchTerm {
	words := strings.Fields(strings.ToLower(query))
	terms := make([]catalogueSearchTerm, 0, len(words))
	for _, word := range words {
		terms = append(terms, catalogueSearchTerm{text: word, compact: compactSearchTerm(word)})
	}
	return terms
}

func (row catalogueRow) matchesSearch(terms []catalogueSearchTerm) bool {
	if len(terms) == 0 {
		return true
	}
	fields := []string{row.entry.Name, row.entry.ID, row.entry.Category, row.entry.Description, row.displayStatus()}
	text := strings.ToLower(strings.Join(append(fields, row.entry.Keywords...), " "))
	compact := compactSearchTerm(text)
	for _, term := range terms {
		if !strings.Contains(text, term.text) && (term.compact == "" || !strings.Contains(compact, term.compact)) {
			return false
		}
	}
	return true
}

func compactSearchTerm(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, text)
}

func (row catalogueRow) displayStatus() string {
	switch row.entry.State {
	case "in-progress":
		return statusInProgress
	case "retired":
		return statusRetired
	default:
		return row.status
	}
}

func (row catalogueRow) canInstall() bool {
	return row.err == nil && row.entry.Installable() &&
		row.entry.Package != "" && row.status != mods.StatusNewer
}

func (row catalogueRow) canImport() bool {
	return row.err == nil && row.entry.Installable() &&
		row.entry.Mode == "" && len(row.entry.Files) > 0
}

func (row catalogueRow) canChooseDLL() bool {
	dllCount := 0
	for _, filename := range row.entry.Files {
		switch strings.ToLower(path.Ext(filename)) {
		case ".dll":
			dllCount++
		case ".txt", ".md":
		default:
			return false
		}
	}
	return dllCount == 1
}

func (row catalogueRow) canRemove() bool {
	if row.err != nil {
		return false
	}
	switch row.status {
	case mods.StatusInstalled, mods.StatusNewer, mods.StatusUpdate, mods.StatusRepair, statusOtherProfile:
		return true
	default:
		return false
	}
}

func (row catalogueRow) detailBody() string {
	var paragraphs []string
	switch row.entry.State {
	case "in-progress":
		note := row.entry.Notes
		if note == "" {
			note = "This plug-in is still in development."
		}
		paragraphs = append(paragraphs, note)
	case "retired":
		note := row.entry.Notes
		if note == "" {
			note = "This plug-in has been retired from the catalogue."
		}
		paragraphs = append(paragraphs, note)
	}
	if !row.entry.Installable() && row.canRemove() {
		paragraphs = append(paragraphs, "You can remove the installed copy.")
	}
	paragraphs = appendParagraph(paragraphs, row.entry.Description)
	if row.entry.Installable() && row.entry.Notes != "" {
		paragraphs = append(paragraphs, "Release notes\n"+row.entry.Notes)
	}
	if row.err != nil {
		paragraphs = append(paragraphs, row.err.Error())
	}
	paragraphs = appendParagraph(paragraphs, row.entry.Hint)
	if row.entry.Mode == "" && len(row.entry.Files) > 0 {
		files := make([]string, 0, len(row.entry.Files))
		for _, filename := range row.entry.Files {
			files = append(files, path.Base(filename))
		}
		paragraphs = append(paragraphs, "Profile files\n"+strings.Join(files, ", "))
	}
	return strings.Join(paragraphs, "\n\n")
}

func appendParagraph(paragraphs []string, text string) []string {
	if text != "" {
		return append(paragraphs, text)
	}
	return paragraphs
}
