package main

import (
	"slices"
	"strconv"
	"strings"

	"0pass/internal/vault"

	lip "github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	bold   = lip.NewStyle().Bold(true).Render
	dim    = lip.NewStyle().Faint(true).Render
	accent = lip.NewStyle().Bold(true).Foreground(lip.Color("6")).Render
)

func space(n int) string { return strings.Repeat(" ", max(0, n)) }

func single(s string) string { return strings.ReplaceAll(clean(s), "\n", " ") }

func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

func fit(s string, w int) string {
	s = clip(s, w)
	return s + space(w-lip.Width(s))
}

func apart(left, right string, w int) string {
	n := lip.Width(right)
	if n == 0 || n > w-4 {
		return fit(left, w)
	}
	return fit(left, w-n-2) + "  " + right
}

func mark(s string, i int) string {
	r := []rune(s)
	i = min(max(0, i), len(r))
	return string(r[:i]) + "▏" + string(r[i:])
}

// Keep the insertion point visible in a single-line prompt.
func prompt(s string, i, w int) string {
	r := []rune(s)
	i = min(i, len(r))
	start := max(0, lip.Width(string(r[:i]))-w+3)
	marked := single(mark(s, i))
	if start > 0 {
		marked = ansi.TruncateLeft(marked, start, "…")
	}
	return clip(marked, w)
}

type layout struct {
	width, margin, side, detail, rows, listRows int
	split, large                                bool
}

func (m model) layout() layout {
	l := layout{margin: 1, split: m.width >= 76, rows: m.height - 4}
	l.large = l.split && m.height >= 22
	if l.large {
		l.margin = 2
		l.rows -= 3
	}
	l.width = m.width - 2*l.margin
	if l.split {
		l.side = min(34, l.width*28/100)
		l.detail = l.width - l.side - 5 // Two spaces on either side of the divider.
		l.listRows = l.rows
	} else {
		l.side, l.detail = l.width, l.width
		l.listRows = 3
		l.rows -= l.listRows + 1
	}
	return l
}

func (m model) header(w int) string {
	switch {
	case m.creatingSpace:
		return accent("New space  ") + prompt(m.spaceName, m.cursor, w-11)
	case m.search:
		return accent("/ ") + prompt(m.query, m.cursor, w-2)
	case m.links != nil:
		return accent("/ ") + prompt(m.linkQuery, len([]rune(m.linkQuery)), w-2)
	}

	sep := dim(" / ")
	path := "Notes"
	if !m.notes {
		name := single(m.group)
		if m.overview || name == "" {
			name = "Spaces"
		}
		path = "Passwords" + sep + name
	}
	if w >= 46 {
		path = bold("0pass") + sep + path
	}

	if m.form && m.picker == "" {
		action := "Edit"
		if m.target < 0 {
			action = "New"
		}
		if m.notes {
			action += " note"
		} else {
			action += " card"
		}
		if m.dirty() {
			action += " *"
		}
		return apart(path, bold(action), w)
	}

	var filter string
	if m.picker == "" && m.confirm == "" {
		if m.tag != "" {
			filter = "#" + single(m.tag)
		}
		if m.query != "" {
			filter = strings.TrimSpace(filter + "  / " + single(m.query))
		} else if filter == "" && m.update != nil {
			filter = accent("u") + " Update " + m.update.tag
			if w >= 76 {
				filter += dim("   / Search")
			}
		} else if filter == "" {
			filter = dim("/ Search")
		}
	}
	return apart(path, clip(filter, w/2), w)
}

func window(n, pos, rows int) int { return min(max(0, pos-rows/2), max(0, n-rows)) }

func listLine(name, badge string, w int, selected, focus bool) string {
	left := "  " + single(name)
	if selected {
		left = "› " + single(name)
		if focus {
			left = accent(left)
		}
	}
	return apart(left, dim(single(badge)), w)
}

func (m model) entryLabel(id int, w int) (string, string) {
	v := m.data.Entries[id]
	name := v.Name
	badge := ""
	if depth := m.index.depth[id]; depth > 0 {
		name = space(2*(depth-1)) + "↳ " + name
	}
	if n := m.index.children[v.ID]; n > 0 {
		badge = strconv.Itoa(n)
	}
	if w >= 45 {
		if ts := tags(v.Tags); len(ts) > 0 {
			labels := "#" + strings.Join(ts, "  #")
			badge = clip(labels, w/3)
		}
	}
	return name, badge
}

func (m model) sidebarRows(ids []int, l layout) []string {
	count, pos := len(ids), m.pos
	if m.overview {
		count = len(m.data.Spaces)
		pos = slices.Index(m.data.Spaces, m.group)
	} else if m.form && m.target < 0 {
		pos = count
		count++
	}
	focus := !m.form && m.picker == "" && m.confirm == "" && !m.search && !m.creatingSpace
	lines := make([]string, 0, l.listRows)
	start := window(count, pos, l.listRows)
	for i := start; i < start+l.listRows; i++ {
		if i >= count {
			lines = append(lines, space(l.side))
			continue
		}
		var name, badge string
		switch {
		case m.overview:
			name = m.data.Spaces[i]
			badge = strconv.Itoa(len(m.index.spaces[name]))
		case m.form && i == pos && m.target < 0:
			name = m.draft[0].Value
			if name == "" {
				name = "Untitled"
			}
			badge = "+"
		default:
			name, badge = m.entryLabel(ids[i], l.side)
		}
		lines = append(lines, listLine(name, badge, l.side, i == pos, focus))
	}
	return lines
}

func (m model) panel(ids []int, l layout) []string {
	w := l.detail
	var lines []string
	start := m.scroll
	above, below := false, false
	menu := func(title string, items []string) {
		lines = []string{bold(title), ""}
		n := l.rows - len(lines)
		first := window(len(items), m.pick, n)
		above, below = first > 0, first+n < len(items)
		for i := first; i < min(len(items), first+n); i++ {
			lines = append(lines, listLine(items[i], "", w, i == m.pick, true))
		}
		if len(items) == 0 {
			lines = append(lines, dim("No matches"))
		}
		start = 0
	}
	switch {
	case m.confirm == "update":
		lines = []string{bold("Update " + version + " → " + m.update.tag + "?")}
	case m.confirm != "":
		lines = []string{bold("Delete " + m.confirm + "?"), single(m.subject())}
		if m.confirm == "tag" {
			scope := "Remove this tag from all password cards across all spaces."
			if m.notes {
				scope = "Remove this tag from all notes."
			}
			lines = append(lines, strings.Split(ansi.Wrap(scope, w, ""), "\n")...)
		}
	case m.links != nil:
		title := "Linked cards"
		if m.choosingParent {
			title = "Choose parent"
		}
		opts := m.filteredLinks()
		items := make([]string, len(opts))
		for i, o := range opts {
			items[i] = o.title
		}
		menu(title, items)
	case m.picker != "":
		items := slices.Clone(m.options())
		title := "Filter by tag"
		if m.picker == "spaces" {
			title = "Choose space"
		}
		if m.picker == "tags" {
			title = "Select tags"
			chosen := tags(m.draft[2].Value)
			for i, t := range items {
				if slices.Contains(chosen, t) {
					items[i] = "✓ " + t
				} else {
					items[i] = "  " + t
				}
			}
		}
		menu(title, items)
	case m.overview:
		start = min(start, max(0, len(ids)-l.rows))
		above, below = start > 0, start+l.rows < len(ids)
		for _, id := range ids[start:min(len(ids), start+l.rows)] {
			name, badge := m.entryLabel(id, w)
			lines = append(lines, apart(single(name), dim(single(badge)), w))
		}
		start = 0
	case m.form:
		var cursor int
		lines, cursor = m.renderRows(m.draft, m.parentID, w)
		start = max(0, cursor-l.rows+2)
	case len(ids) > 0:
		v := m.data.Entries[ids[m.pos]]
		lines, _ = m.renderRows(rowsFor(v), v.ParentID, w)
	}
	if len(lines) == 0 {
		label := "No cards yet"
		switch {
		case m.query != "" || m.tag != "":
			label = "No matches"
		case m.notes:
			label = "No notes yet"
		case m.group == "":
			label = "No spaces yet"
		}
		lines = []string{dim(label)}
	}
	start = min(start, max(0, len(lines)-l.rows))
	result := make([]string, l.rows)
	for i := range result {
		if start+i < len(lines) {
			result[i] = lines[start+i]
		}
		result[i] = fit(result[i], w)
	}
	if above || start > 0 {
		result[0] += dim("↑")
	}
	if below || start+l.rows < len(lines) {
		result[l.rows-1] += dim("↓")
	}
	return result
}

// Reserve room for an existing parent or the focused parent selector.
func (m model) signature(name, parent string, w int, selected bool) string {
	focus := selected && m.col == parentColumn
	var suffix string
	if focus && parent == "" {
		parent = "choose"
	}
	if parent != "" {
		pair := "<" + clip(single(parent), w/2) + ">"
		suffix = dim(pair)
		if focus {
			suffix = accent("▏" + pair)
		}
	}
	w -= lip.Width(suffix)
	if selected && m.col == valueColumn {
		name = prompt(m.draft[0].Value, m.cursor, w)
	}
	return bold(clip(single(name), w)) + suffix
}

func (m model) renderRows(rows []vault.Field, parentID string, w int) ([]string, int) {
	var lines []string
	cursor := 0
	labelW := 8
	for _, f := range rows {
		labelW = max(labelW, lip.Width(single(f.Label))+2)
	}
	labelW = min(labelW, 19, w/3)
	valueW := w - labelW - 2
	for i, f := range rows {
		if !m.form {
			switch {
			case i == 0:
				lines = append(lines, m.signature(f.Value, m.parentName(parentID), w, false))
				continue
			case !m.notes && i == 1, i < firstCustom && f.Value == "", f.Label == "" && f.Value == "":
				continue
			case m.notes && i == 3:
				if f.Value != "" {
					lines = append(lines, "")
					lines = append(lines, strings.Split(ansi.Wrap(clean(f.Value), w, ""), "\n")...)
				}
				continue
			}
		}
		if i == firstCustom && !m.notes {
			lines = append(lines, "")
		}

		selected := m.form && i == m.field
		activeLabel := selected && m.col == labelColumn
		activeValue := selected && m.col == valueColumn
		if selected {
			cursor = len(lines)
		}
		label, value := f.Label, f.Value
		if f.Secret || secretName(label) {
			if value != "" && !activeValue {
				value = "••••••••"
			} else {
				value = strings.Repeat("•", len([]rune(value)))
			}
		}
		if selected && m.moveFrom == 0 {
			if activeLabel {
				label = mark(label, m.cursor)
			}
			if activeValue {
				value = mark(value, m.cursor)
			}
		}
		if i == 2 && !activeValue && f.Value != "" {
			value = "#" + strings.Join(tags(value), "  #")
		}
		if label == "" {
			label = "—"
		}
		if value == "" {
			value = "—"
		}
		if selected && m.moveFrom != 0 {
			label = "↕ " + label
		}
		labels := strings.Split(ansi.Hardwrap(single(label), labelW, true), "\n")
		values := strings.Split(ansi.Hardwrap(clean(value), valueW, true), "\n")
		if i == 0 {
			values = []string{m.signature(value, m.parentName(parentID), valueW, selected)}
		}
		for j := 0; j < max(len(labels), len(values)); j++ {
			l, r := "", ""
			if j < len(labels) {
				l = labels[j]
			}
			if j < len(values) {
				r = values[j]
			}
			if (activeLabel && strings.Contains(l, "▏")) || (activeValue && strings.Contains(r, "▏")) {
				cursor = len(lines)
			}
			if selected {
				l = accent(l)
			} else {
				l = dim(l)
			}
			lines = append(lines, fit(l, labelW)+"  "+r)
		}
	}
	return lines, cursor
}

func (m model) hints(empty bool) (string, string) {
	switch {
	case m.discard:
		return "y Discard   Esc Keep editing", "Discard unsaved changes?"
	case m.confirm == "update":
		return "y Update and exit   Esc Cancel", ""
	case m.confirm != "":
		return "y Delete   Esc Cancel", ""
	case m.links != nil:
		return "↑↓ Select   Enter Choose   Esc Back", ""
	case m.picker == "tags":
		return "Space Toggle   Enter Done   Esc Back", ""
	case m.picker == "filter":
		return "Enter Apply   d Delete   Esc Back", ""
	case m.picker != "":
		return "Enter Choose   Esc Back", ""
	case m.creatingSpace:
		return "Enter Create   Esc Cancel", ""
	case m.search:
		return "Enter Apply   Esc Cancel", "#tag for an exact match"
	case m.moveFrom != 0:
		return "↑↓ Move   Enter Place   Esc Cancel", ""
	case m.form:
		main := "Ctrl+S Save   Esc Back"
		if !m.notes && m.target >= 0 {
			main += "   Ctrl+G Links"
		}
		if m.field == 0 && !m.notes {
			if m.col == parentColumn {
				return main, "Tab Choose parent   Ctrl+U Unlink"
			}
			return main, "Tab Parent   Shift+←/→ Switch"
		}
		if m.field == 2 {
			return main, "Tab Tags"
		}
		if !m.notes && m.field == 1 {
			return main, "Tab Spaces"
		}
		if m.custom() {
			if m.width < 44 {
				return main, "^N Row   ^R Move   ^P Secret"
			}
			return main, "Ctrl+N Row   Ctrl+R Move   Ctrl+P Secret"
		}
		return main, "Ctrl+C Copy"
	}

	nav := "Tab Notes   q Lock"
	if m.notes {
		nav = "Tab Passwords   q Lock"
	}
	filtered := m.query != "" || m.tag != ""
	if filtered {
		nav = "Esc Clear   " + nav
	} else if !m.notes && !m.overview {
		nav = "← Back   " + nav
	}
	switch {
	case m.overview && empty:
		return "s New space", nav
	case m.overview && m.width < 48 && filtered:
		return "→ Open   t Tags   d Delete", nav
	case m.overview && m.width < 48:
		return "→ Open   n Card   s Space   t Tags", "d Delete   " + nav
	case m.overview:
		return "→ Open   n Card   s Space   t Tags   d Delete", nav
	case empty && m.notes:
		return "n New note", nav
	case empty:
		return "n New card", nav
	default:
		return "→ Edit   n New   t Tags   d Delete", nav
	}
}

func shortcuts(s string) string {
	parts := strings.Split(s, "   ")
	for i, p := range parts {
		if k, name, ok := strings.Cut(p, " "); ok {
			parts[i] = k + dim(" "+name)
		}
	}
	return strings.Join(parts, "   ")
}

func (m model) footer(w int, empty bool) []string {
	main, context := m.hints(empty)
	main = shortcuts(main)
	switch {
	case m.status != "":
		context = bold(single(m.status))
	case m.discard:
		context = bold(context)
	case m.search:
		context = dim(context)
	default:
		context = shortcuts(context)
	}
	if lip.Width(main)+lip.Width(context)+3 <= w {
		return []string{"", apart(main, context, w)}
	}
	return []string{fit(main, w), fit(context, w)}
}

func (m model) View() string {
	if m.width < 40 || m.height < 18 {
		return clip("0pass · Resize to 40 × 18", m.width)
	}
	l := m.layout()
	ids := m.matches()
	empty := len(ids) == 0 && (!m.overview || m.group == "")
	rule := dim(strings.Repeat("─", l.width))
	rows := make([]string, 0, m.height)
	footer := m.footer(l.width, empty)
	if l.large {
		rows = append(rows, "")
		footer = append(footer, "")
	}
	rows = append(rows, m.header(l.width), rule)
	if l.large {
		rows = append(rows, "")
	}
	detail := m.panel(ids, l)
	if empty && !m.form && m.picker == "" {
		rows = append(rows, detail[0])
		for len(rows) < m.height-len(footer) {
			rows = append(rows, "")
		}
	} else if l.split {
		divider := dim("  │  ")
		for i, left := range m.sidebarRows(ids, l) {
			rows = append(rows, left+divider+detail[i])
		}
	} else {
		rows = append(rows, m.sidebarRows(ids, l)...)
		rows = append(rows, rule)
		rows = append(rows, detail...)
	}
	rows = append(rows, footer...)
	pad := space(l.margin)
	for i, row := range rows {
		rows[i] = pad + row
	}
	return strings.Join(rows, "\n")
}
