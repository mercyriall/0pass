package main

import (
	"crypto/rand"
	"slices"
	"strings"

	"0pass/internal/vault"
	tea "github.com/charmbracelet/bubbletea"
)

func tagList(d *vault.Data, notes bool) *[]string {
	if notes {
		return &d.NoteTags
	}
	return &d.PasswordTags
}

func include(list []string, name string) []string {
	if slices.Contains(list, name) {
		return list
	}
	return append(slices.Clip(list), name)
}

func without(list []string, name string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == name })
}

func register(d *vault.Data, v vault.Entry) {
	if !v.IsNote {
		d.Spaces = include(d.Spaces, groupOf(v))
	}
	list := tagList(d, v.IsNote)
	for _, t := range tags(v.Tags) {
		*list = include(*list, t)
	}
}

func (m *model) prepare() {
	// A missing catalog is a legacy vault. An empty one is intentional.
	if m.data.Spaces == nil {
		m.data.Spaces = []string{"personal", "work"}
	}
	for i, v := range m.data.Entries {
		if !v.IsNote {
			if v.ID == "" {
				m.data.Entries[i].ID = rand.Text()
			}
			m.data.Entries[i].Group = groupOf(v)
		}
		register(&m.data, v)
	}
	m.reindex()
	m.showSpaces()
}

func (m *model) showSpaces() {
	m.overview = true
	m.reset()
	if len(m.data.Spaces) == 0 {
		m.group = ""
	} else if !slices.Contains(m.data.Spaces, m.group) {
		m.group = m.data.Spaces[0]
	}
}

func (m *model) commit(d vault.Data) bool {
	if vault.Save(m.path, m.key, d) != nil {
		m.status = "Save failed"
		return false
	}
	m.data = d
	m.reindex()
	return true
}

func (m *model) addSpace() {
	name := strings.ToLower(strings.TrimSpace(m.spaceName))
	if name == "" {
		m.status = "Enter a space name"
		return
	}
	if slices.Contains(m.data.Spaces, name) {
		m.status = "Space already exists"
		return
	}
	d := m.data
	d.Spaces = include(d.Spaces, name)
	if m.commit(d) {
		m.group = name
		m.creatingSpace = false
		m.showSpaces()
	}
}

func (m model) options() []string {
	if m.picker == "spaces" {
		return m.data.Spaces
	}
	list := *tagList(&m.data, m.notes)
	if m.picker == "filter" {
		return append([]string{"All tags"}, list...)
	}
	return list
}

func (m *model) choose(k tea.KeyMsg) {
	opts := m.options()
	switch k.String() {
	case "esc", "left", "shift+left":
		m.picker = ""
	case "up":
		m.pick = (m.pick + len(opts) - 1) % len(opts)
	case "down", "tab":
		m.pick = (m.pick + 1) % len(opts)
	case "d", "delete":
		if m.picker == "filter" && m.pick > 0 {
			m.confirm = "tag"
		}
	case "enter", "right", " ":
		value := opts[m.pick]
		switch m.picker {
		case "filter":
			m.tag = value
			if m.pick == 0 {
				m.tag = ""
			}
			m.reset()
		case "spaces":
			m.draft[1].Value = value
			m.focus(1, false)
		case "tags":
			if m.toggledTags && k.String() != " " {
				m.picker = ""
				return
			}
			m.toggledTags = true
			list := tags(m.draft[2].Value)
			if slices.Contains(list, value) {
				list = without(list, value)
			} else {
				list = append(list, value)
			}
			m.draft[2].Value = strings.Join(list, ", ")
			m.focus(2, false)
			if k.String() == " " {
				return
			}
		}
		m.picker = ""
	}
}

func (m model) occupied() bool { return len(m.index.spaces[m.group]) > 0 }

func (m model) subject() string {
	switch m.confirm {
	case "space":
		return m.group
	case "tag":
		return m.options()[m.pick]
	case "card":
		return m.data.Entries[m.matches()[m.pos]].Name
	}
	return ""
}

func (m *model) remove() {
	d := m.data
	switch m.confirm {
	case "space":
		if m.occupied() {
			m.status = "Move or delete all cards first"
			return
		}
		d.Spaces = without(d.Spaces, m.group)
	case "card":
		i := m.matches()[m.pos]
		if m.hasChildren(d.Entries[i].ID) {
			m.status = "Unlink child cards before deleting"
			return
		}
		d.Entries = slices.Delete(slices.Clone(d.Entries), i, i+1)
	case "tag":
		name := m.subject()
		list := tagList(&d, m.notes)
		*list = without(*list, name)
		d.Entries = slices.Clone(d.Entries)
		for i, v := range d.Entries {
			if v.IsNote == m.notes && slices.Contains(tags(v.Tags), name) {
				d.Entries[i].Tags = strings.Join(without(tags(v.Tags), name), ", ")
			}
		}
	}
	if !m.commit(d) {
		return
	}
	if m.confirm == "tag" {
		m.tag = ""
		m.picker = ""
	}
	if m.confirm == "space" {
		m.showSpaces()
	}
	m.reset()
	m.status = "Deleted " + m.confirm
}

// Rebuild only after loading or committing. Keystrokes and resizes do not
// change the order of the hierarchy.
type catalogIndex struct {
	byID     map[string]int
	spaces   map[string][]int
	notes    []int
	children map[string]int
	depth    []int
}

func (m *model) reindex() {
	idx := catalogIndex{
		byID: make(map[string]int), spaces: make(map[string][]int),
		children: make(map[string]int), depth: make([]int, len(m.data.Entries)),
	}
	for i, v := range m.data.Entries {
		if v.IsNote {
			idx.notes = append(idx.notes, i)
			continue
		}
		idx.byID[v.ID] = i
		g := groupOf(v)
		idx.spaces[g] = append(idx.spaces[g], i)
		if v.ParentID != "" {
			idx.children[v.ParentID]++
		}
	}
	for g, ids := range idx.spaces {
		order := m.tree(ids)
		idx.spaces[g] = order
		for _, i := range order {
			if parent, ok := idx.byID[m.data.Entries[i].ParentID]; ok {
				idx.depth[i] = min(3, idx.depth[parent]+1)
			}
		}
	}
	m.index = idx
}

func (m model) matches() []int {
	ids := m.index.spaces[m.group]
	if m.notes {
		ids = m.index.notes
	}
	q := strings.ToLower(strings.TrimSpace(m.query))
	if q == "" && m.tag == "" {
		return ids
	}
	var out []int
	for _, i := range ids {
		v := m.data.Entries[i]
		if m.tag != "" && !slices.Contains(tags(v.Tags), m.tag) {
			continue
		}
		if strings.HasPrefix(q, "#") {
			if !slices.Contains(tags(v.Tags), q[1:]) {
				continue
			}
		} else if q != "" && !m.matchesText(v, q) {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (m model) matchesText(v vault.Entry, q string) bool {
	for _, s := range []string{v.Name, v.URL, v.Login, v.Email, v.Phone, v.Tags, v.Note, m.parentName(v.ParentID)} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	for _, f := range v.Fields {
		if strings.Contains(strings.ToLower(f.Label), q) {
			return true
		}
		if !f.Secret && !secretName(f.Label) && strings.Contains(strings.ToLower(f.Value), q) {
			return true
		}
	}
	return false
}
