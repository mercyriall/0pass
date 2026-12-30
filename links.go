package main

import (
	"crypto/rand"
	"slices"
	"strings"

	"0pass/internal/vault"
	tea "github.com/charmbracelet/bubbletea"
)

type linkOption struct {
	title string
	index int
}

func (m model) dirty() bool {
	return m.parentID != m.initialParent || !slices.Equal(m.draft, m.original)
}

func (m model) parentName(id string) string {
	if id == "" {
		return ""
	}
	if i, ok := m.index.byID[id]; ok {
		return m.data.Entries[i].Name
	}
	return "Missing card"
}

func (m model) hasChildren(id string) bool {
	return id != "" && m.index.children[id] > 0
}

func (m *model) focusParent() {
	m.field = 0
	m.col = parentColumn
	m.cursor = 0
}

// A parent must belong to this space and must not be a descendant.
func (m model) parents(space string) map[string]bool {
	allowed := map[string]bool{}
	children := map[string][]string{}
	for _, v := range m.data.Entries {
		if v.IsNote || groupOf(v) != space {
			continue
		}
		allowed[v.ID] = true
		children[v.ParentID] = append(children[v.ParentID], v.ID)
	}
	if m.target >= 0 {
		pending := []string{m.data.Entries[m.target].ID}
		for len(pending) > 0 {
			id := pending[0]
			pending = pending[1:]
			if allowed[id] {
				delete(allowed, id)
				pending = append(pending, children[id]...)
			}
		}
	}
	return allowed
}

func (m *model) attach(v *vault.Entry) bool {
	if m.target < 0 {
		v.ID = rand.Text()
	} else {
		old := m.data.Entries[m.target]
		v.ID = old.ID
		if groupOf(old) != v.Group && m.hasChildren(v.ID) {
			m.status = "Unlink child cards before moving spaces"
			return false
		}
	}
	if m.parentID != "" && !m.parents(v.Group)[m.parentID] {
		m.status = "Choose a parent in this space or unlink"
		m.focusParent()
		return false
	}
	v.ParentID = m.parentID
	return true
}

func (m *model) setParent(index int) {
	m.parentID = ""
	if index >= 0 {
		m.parentID = m.data.Entries[index].ID
	}
	m.focusParent()
}

func (m *model) showLinks(choose bool) {
	if !choose && (m.target < 0 || m.dirty()) {
		m.status = "Save changes with Ctrl+S before switching"
		return
	}
	m.choosingParent = choose
	m.linkQuery = ""
	m.pick = 0
	space := strings.ToLower(strings.TrimSpace(m.draft[1].Value))
	if space == "" {
		m.status = "Choose a space first"
		return
	}
	entries := m.data.Entries
	counts := map[string]int{}
	for _, v := range entries {
		if !v.IsNote && groupOf(v) == space {
			counts[v.Name]++
		}
	}
	add := func(prefix string, i int) {
		v := entries[i]
		name := v.Name
		if counts[name] > 1 {
			name += " · " + v.ID[:min(6, len(v.ID))]
		}
		m.links = append(m.links, linkOption{prefix + name, i})
	}
	if choose {
		allowed := m.parents(space)
		m.links = []linkOption{{"No parent", -1}}
		for i, v := range entries {
			if !allowed[v.ID] {
				continue
			}
			if v.ID == m.parentID {
				m.pick = len(m.links)
			}
			add("", i)
		}
		return
	}
	current := entries[m.target]
	for i, v := range entries {
		if current.ParentID != "" && current.ParentID == v.ID {
			add("↑ ", i)
		}
	}
	for i, v := range entries {
		if v.ParentID == current.ID {
			add("↳ ", i)
		}
	}
	if current.ParentID != "" {
		for i, v := range entries {
			if i != m.target && v.ParentID == current.ParentID {
				add("↔ ", i)
			}
		}
	}
	m.links = append(m.links, linkOption{"+ New child card", -1})
}

func (m model) filteredLinks() []linkOption {
	if m.linkQuery == "" {
		return m.links
	}
	var opts []linkOption
	q := strings.ToLower(m.linkQuery)
	for _, o := range m.links {
		if o.index >= 0 && strings.Contains(strings.ToLower(m.data.Entries[o.index].Name), q) {
			opts = append(opts, o)
		}
	}
	return opts
}

func (m *model) linkKey(k tea.KeyMsg) {
	opts := m.filteredLinks()
	switch k.Type {
	case tea.KeyEsc, tea.KeyLeft, tea.KeyShiftLeft:
		m.links = nil
	case tea.KeyDown, tea.KeyTab:
		if len(opts) > 0 {
			m.pick = (m.pick + 1) % len(opts)
		}
	case tea.KeyUp:
		if len(opts) > 0 {
			m.pick = (m.pick + len(opts) - 1) % len(opts)
		}
	case tea.KeyBackspace:
		if r := []rune(m.linkQuery); len(r) > 0 {
			m.linkQuery = string(r[:len(r)-1])
		}
		m.pick = 0
	case tea.KeyCtrlU:
		m.linkQuery = ""
		m.pick = 0
	case tea.KeySpace, tea.KeyRunes:
		s := string(k.Runes)
		if k.Type == tea.KeySpace {
			s = " "
		}
		m.linkQuery += strings.ReplaceAll(clean(s), "\n", " ")
		m.pick = 0
	case tea.KeyRight, tea.KeyEnter:
		if len(opts) == 0 {
			return
		}
		i := opts[m.pick].index
		m.links = nil
		if m.choosingParent {
			m.setParent(i)
			return
		}
		if i < 0 {
			parent := m.target
			m.open(true)
			m.setParent(parent)
			m.initialParent = m.parentID
			m.original = slices.Clone(m.draft)
			m.focus(0, false)
			return
		}
		m.group = groupOf(m.data.Entries[i])
		m.tag = ""
		m.query = ""
		m.pos = slices.Index(m.matches(), i)
		if m.pos < 0 {
			m.pos = 0
			m.status = "Card unavailable"
			return
		}
		m.open(false)
	}
}

// Keep matching children visible even when a filter hides their parent.
func (m model) tree(ids []int) []int {
	children := make(map[string][]int)
	visible := make(map[string]bool)
	for _, i := range ids {
		v := m.data.Entries[i]
		visible[v.ID] = true
		children[v.ParentID] = append(children[v.ParentID], i)
	}
	ordered := make([]int, 0, len(ids))
	var visit func(int)
	visit = func(i int) {
		id := m.data.Entries[i].ID
		if !visible[id] {
			return
		}
		delete(visible, id)
		ordered = append(ordered, i)
		for _, child := range children[id] {
			visit(child)
		}
	}
	for _, i := range ids {
		if !visible[m.data.Entries[i].ParentID] {
			visit(i)
		}
	}
	if len(ordered) != len(ids) {
		return ids
	}
	return ordered
}
