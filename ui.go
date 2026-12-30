package main

import (
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"0pass/internal/vault"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
)

type column int

const (
	valueColumn column = iota
	labelColumn
	parentColumn
)

const (
	firstCustom = 3
	idleTimeout = 5 * time.Minute
)

type model struct {
	data              vault.Data
	index             catalogIndex
	path, key, status string
	last              time.Time
	width, height     int
	update            *releaseUpdate
	approvedUpdate    *releaseUpdate

	group, tag, query, previousQuery       string
	pos, scroll                            int
	overview, notes, search, creatingSpace bool
	spaceName, picker, confirm             string
	pick                                   int
	toggledTags                            bool

	form, discard                      bool
	draft, original                    []vault.Field
	field, cursor, target, moveFrom    int
	col                                column
	parentID, initialParent, linkQuery string
	links                              []linkOption
	choosingParent                     bool
}

type tick time.Time

func (m model) Init() tea.Cmd {
	if releaseRepo == "" || os.Getenv("ZEROPASS_NO_UPDATE_CHECK") == "1" {
		return m.idleTimer()
	}
	return tea.Batch(m.idleTimer(), func() tea.Msg {
		update, _ := checkUpdate()
		return update
	})
}

func (m model) idleTimer() tea.Cmd {
	return tea.Tick(time.Until(m.last.Add(idleTimeout)), func(t time.Time) tea.Msg { return tick(t) })
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) || r == '\n' {
			return r
		}
		return -1
	}, s)
}

// Keep old account fields readable until the account is edited.
func rowsFor(v vault.Entry) []vault.Field {
	var rows []vault.Field
	add := func(label, value string, secret bool) {
		rows = append(rows, vault.Field{Label: label, Value: value, Secret: secret})
	}
	if v.IsNote {
		add("Title", v.Name, false)
		add("URL", v.URL, false)
		add("Tags", v.Tags, false)
		add("Text", v.Note, false)
		return rows
	}
	add("Name", v.Name, false)
	add("Space", v.Group, false)
	add("Tags", v.Tags, false)

	for _, f := range []vault.Field{
		{Label: "URL", Value: v.URL},
		{Label: "Login", Value: v.Login},
		{Label: "Email", Value: v.Email},
		{Label: "Phone", Value: v.Phone},
		{Label: "Password", Value: v.Password, Secret: true},
		{Label: "Notes", Value: v.Note},
	} {
		if f.Value != "" {
			rows = append(rows, f)
		}
	}
	for _, f := range v.Fields {
		f.Secret = f.Secret || secretName(f.Label)
		rows = append(rows, f)
	}

	return rows
}

func tags(s string) []string {
	var result []string
	for _, t := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",;#", r) }) {
		if !slices.Contains(result, t) {
			result = append(result, t)
		}
	}
	return result
}

func groupOf(v vault.Entry) string {
	g := strings.ToLower(strings.TrimSpace(v.Group))
	if g == "" {
		return "personal"
	}
	return g
}

func (m *model) reset() {
	m.pos, m.scroll, m.field = 0, 0, 0
	m.col = valueColumn
}

func (m *model) custom() bool { return !m.notes && m.field >= firstCustom }

func (m *model) cell() *string {
	if m.creatingSpace {
		return &m.spaceName
	}
	if m.search {
		return &m.query
	}
	if m.col == labelColumn {
		return &m.draft[m.field].Label
	}
	return &m.draft[m.field].Value
}

func (m *model) focus(i int, label bool) {
	m.field = i
	m.col = valueColumn
	if label && m.custom() {
		m.col = labelColumn
	}
	m.cursor = utf8.RuneCountInString(*m.cell())
}

func (m *model) save() {
	if m.target >= 0 && !m.dirty() {
		m.status = "Already saved"
		return
	}
	if strings.TrimSpace(m.draft[0].Value) == "" {
		m.focus(0, false)
		m.status = "Enter a title"
		return
	}
	v := vault.Entry{IsNote: m.notes, Name: strings.TrimSpace(m.draft[0].Value), Tags: strings.Join(tags(m.draft[2].Value), ", ")}
	if m.notes {
		v.URL = m.draft[1].Value
		v.Note = m.draft[3].Value
	} else {
		v.Group = strings.ToLower(strings.TrimSpace(m.draft[1].Value))
		if v.Group == "" {
			m.focus(1, false)
			m.status = "Choose or enter a space"
			return
		}
		if !m.attach(&v) {
			return
		}
		for _, f := range m.draft[firstCustom:] {
			f.Label = strings.TrimSpace(f.Label)
			f.Secret = f.Secret || secretName(f.Label)
			v.Fields = append(v.Fields, f)
		}
	}
	d := m.data
	d.Entries = slices.Clone(d.Entries)
	idx := m.target
	if idx < 0 {
		idx = len(d.Entries)
		d.Entries = append(d.Entries, v)
	} else {
		d.Entries[idx] = v
	}
	register(&d, v)
	if !m.commit(d) {
		return
	}
	m.query = ""
	field, col, cursor := m.field, m.col, m.cursor
	m.reset()
	if !m.notes {
		m.overview = false
		m.group = groupOf(v)
	}
	if !slices.Contains(tags(v.Tags), m.tag) {
		m.tag = ""
	}
	for i, id := range m.matches() {
		if id == idx {
			m.pos = i
			break
		}
	}
	m.open(false)
	m.field = min(field, len(m.draft)-1)
	m.col = col
	m.cursor = min(cursor, utf8.RuneCountInString(*m.cell()))
	m.status = "Saved locally"
}

func (m *model) leaveCard() {
	if !m.dirty() {
		m.closeCard()
	} else {
		m.discard = true
	}
}

func (m *model) closeCard() {
	m.form = false
	m.draft = nil
	m.original = nil
	m.col = valueColumn
	m.field = 0
	m.scroll = 0
}

func (m *model) moveRow(to int) {
	if to < firstCustom || to >= len(m.draft) || to == m.field {
		return
	}
	row := m.draft[m.field]
	m.draft = slices.Delete(m.draft, m.field, m.field+1)
	m.draft = slices.Insert(m.draft, to, row)
	m.field = to
}

func (m *model) cardKey(k tea.KeyMsg) bool {
	if m.moveFrom != 0 {
		switch k.Type {
		case tea.KeyUp:
			m.moveRow(m.field - 1)
		case tea.KeyDown:
			m.moveRow(m.field + 1)
		case tea.KeyEnter, tea.KeyRight, tea.KeyCtrlR:
			m.moveFrom = 0
		case tea.KeyEsc, tea.KeyLeft, tea.KeyShiftLeft:
			m.moveRow(m.moveFrom)
			m.moveFrom = 0
		}
		return true
	}
	if !m.notes && k.Type == tea.KeyCtrlG {
		m.showLinks(false)
		return true
	}
	if m.col == parentColumn && k.Type != tea.KeyCtrlS && k.Type != tea.KeyCtrlN && k.Type != tea.KeyEsc {
		switch k.Type {
		case tea.KeyTab, tea.KeyEnter, tea.KeyRight, tea.KeyShiftRight:
			m.showLinks(true)
		case tea.KeyLeft, tea.KeyShiftLeft:
			m.focus(0, false)
		case tea.KeyCtrlU, tea.KeyCtrlH, tea.KeyCtrlK, tea.KeyDelete, tea.KeyBackspace:
			m.setParent(-1)
		case tea.KeyCtrlC:
			m.copyValue(vault.Field{Label: "Parent", Value: m.parentName(m.parentID)})
		case tea.KeyRunes, tea.KeySpace:
			if !k.Paste {
				m.showLinks(true)
				if m.links != nil {
					m.linkKey(k)
				}
			}
		case tea.KeyDown:
			m.focus(1, false)
		case tea.KeyUp, tea.KeyShiftTab:
			m.focus(0, false)
		}
		return true
	}
	if !m.notes && m.field == 0 && k.Type == tea.KeyTab {
		m.showLinks(true)
		return true
	}
	switch k.Type {
	case tea.KeyCtrlN:
		if !m.notes {
			next := max(firstCustom, m.field+1)
			m.draft = slices.Insert(m.draft, next, vault.Field{})
			m.focus(next, true)
		}
	case tea.KeyCtrlR:
		if m.custom() {
			m.moveFrom = m.field
		}

	case tea.KeyEsc:
		m.leaveCard()
	case tea.KeyLeft, tea.KeyShiftLeft:
		if k.Type == tea.KeyLeft && m.cursor != 0 {
			return false
		}
		if m.col == labelColumn {
			m.leaveCard()
		} else {
			m.col = labelColumn
			m.cursor = utf8.RuneCountInString(*m.cell())
		}
	case tea.KeyRight, tea.KeyShiftRight:
		if !m.notes && m.field == 0 && m.col == valueColumn && (k.Type == tea.KeyShiftRight || m.cursor == utf8.RuneCountInString(m.draft[0].Value)) {
			m.focusParent()
			return true
		}
		if k.Type == tea.KeyRight {
			return false
		}
		if strings.TrimSpace(m.draft[m.field].Label) == "" && m.draft[m.field].Value == "" {
			m.status = "Name the field first"
			return true
		}
		if secretName(m.draft[m.field].Label) {
			m.draft[m.field].Secret = true
		}
		m.focus(m.field, false)
	default:
		// Fixed labels can be focused for navigation but cannot be renamed.
		if m.col == labelColumn && !m.custom() {
			switch k.Type {
			case tea.KeyRunes, tea.KeySpace, tea.KeyDelete, tea.KeyBackspace, tea.KeyCtrlU, tea.KeyCtrlH, tea.KeyCtrlK:
				m.status = "Shift+→ to edit the value"
				return true
			}
		}
		return false
	}
	return true
}

func (m *model) input(k tea.KeyMsg) {
	if m.form && m.cardKey(k) {
		return
	}
	if (m.creatingSpace || m.search) && (k.Type == tea.KeyEsc || k.Type == tea.KeyShiftLeft || k.Type == tea.KeyLeft && m.cursor == 0) {
		if m.search {
			m.query = m.previousQuery
			m.reset()
		}
		m.creatingSpace = false
		m.search = false
		return
	}
	if m.creatingSpace {
		switch k.Type {
		case tea.KeyEnter, tea.KeyCtrlS:
			m.addSpace()
			return
		case tea.KeyTab, tea.KeyUp, tea.KeyDown, tea.KeyShiftTab:
			return
		}
	}
	if m.form && k.Type == tea.KeyTab && (m.field == 2 || !m.notes && m.field == 1) {
		m.toggledTags = false
		m.picker = "tags"
		if m.field == 1 {
			m.picker = "spaces"
		}
		m.pick = 0
		if m.picker == "spaces" {
			m.pick = max(0, slices.Index(m.data.Spaces, strings.ToLower(strings.TrimSpace(m.draft[1].Value))))
		}
		if len(m.options()) == 0 {
			m.picker = ""
			m.status = "Type a new name"
		}
		return
	}
	p := m.cell()
	multi := m.form && m.col == valueColumn && (m.notes && m.field == 3 || m.custom() && !m.draft[m.field].Secret)
	if m.search {
		m.reset()
	}
	r := []rune(*p)
	i := m.cursor
	insert := ""
	switch k.Type {
	case tea.KeyCtrlS:
		if m.form {
			m.save()
		} else {
			m.search = false
		}
		return
	case tea.KeyCtrlC:
		if m.form {
			m.copyValue(m.draft[m.field])
		}
		return
	case tea.KeyCtrlK, tea.KeyCtrlH:
		if m.form {
			*p = ""
			m.cursor = 0
		}
		return
	case tea.KeyCtrlP:
		if m.form && m.custom() {
			f := &m.draft[m.field]
			if f.Secret && f.Value != "" {
				m.status = "Clear value before removing protection"
				return
			}
			f.Secret = !f.Secret
		}
		return
	case tea.KeyCtrlJ:
		if multi {
			insert = "\n"
		} else {
			return
		}
	case tea.KeyUp, tea.KeyShiftTab:
		if m.form {
			prev := max(0, m.field-1)
			m.focus(prev, m.col == labelColumn || k.Type == tea.KeyShiftTab || strings.TrimSpace(m.draft[prev].Label) == "")
		}
		return
	case tea.KeyDown, tea.KeyEnter, tea.KeyTab, tea.KeyRight:
		if m.search {
			if k.Type == tea.KeyRight {
				m.cursor = min(len(r), i+1)
			} else {
				m.search = false
			}
			return
		}
		if k.Type == tea.KeyRight {
			if i < len(r) {
				m.cursor++
				return
			}
			if m.col == valueColumn {
				if m.form {
					m.copyValue(m.draft[m.field])
				}
				return
			}
		}
		if m.col == labelColumn && k.Type != tea.KeyDown {
			if secretName(*p) {
				m.draft[m.field].Secret = true
			}
			if strings.TrimSpace(*p) == "" && m.draft[m.field].Value == "" {
				m.status = "Name the field first"
				return
			}
			m.focus(m.field, false)
			if k.Type == tea.KeyRight {
				m.cursor = 0
			}
			return
		}

		if m.notes && multi && k.Type == tea.KeyEnter {
			insert = "\n"
		} else {
			if m.field+1 == len(m.draft) {
				if !m.notes {
					m.status = "Ctrl+N adds a row"
				}
				return
			}
			m.focus(m.field+1, k.Type != tea.KeyDown || m.col == labelColumn || strings.TrimSpace(m.draft[m.field+1].Label) == "")
			return
		}
	case tea.KeyLeft, tea.KeyCtrlB:
		m.cursor = max(0, i-1)
		return
	case tea.KeyCtrlF:
		m.cursor = min(len(r), i+1)
		return
	case tea.KeyHome, tea.KeyCtrlA:
		m.cursor = 0
		return
	case tea.KeyEnd, tea.KeyCtrlE:
		m.cursor = len(r)
		return
	case tea.KeyCtrlU:
		*p = ""
		m.cursor = 0
		return
	case tea.KeyBackspace:
		if i > 0 {
			*p = string(r[:i-1]) + string(r[i:])
			m.cursor--
		}
		return
	case tea.KeyDelete:
		if i < len(r) {
			*p = string(r[:i]) + string(r[i+1:])
		}
		return
	case tea.KeySpace:
		insert = " "
	case tea.KeyRunes:
		insert = strings.ReplaceAll(string(k.Runes), "\r\n", "\n")
		if !multi && strings.ContainsAny(insert, "\r\n") {
			m.status = "Single line only"
			return
		}
		if clean(insert) != insert {
			m.status = "Unsupported control character"
			return
		}
	default:
		return
	}
	*p = string(r[:i]) + insert + string(r[i:])
	m.cursor += utf8.RuneCountInString(insert)
}

var secretSeparators = strings.NewReplacer("_", "", "-", "", " ", "")

func secretName(label string) bool {
	switch secretSeparators.Replace(strings.ToLower(strings.TrimSpace(label))) {
	case "password", "pass", "passwd", "пароль", "pin", "пин", "token", "secret", "apikey", "apitoken", "passphrase",
		"accesstoken", "refreshtoken", "clientsecret", "secretkey", "privatekey", "recoverycode", "токен":
		return true
	}
	return false
}

func (m *model) copyValue(f vault.Field) {
	if f.Value == "" {
		m.status = "Empty field"
	} else if clipboard.WriteAll(f.Value) != nil {
		m.status = "Clipboard unavailable"
	} else {
		m.status = "Copied " + f.Label
		if f.Secret || secretName(f.Label) {
			m.status = "Secret copied · clear clipboard after use"
		}
	}
}

func (m *model) open(newCard bool) {
	v := vault.Entry{IsNote: m.notes, Group: m.group, Tags: m.tag}
	m.target = -1
	if !newCard {
		ids := m.matches()
		if len(ids) == 0 {
			return
		}
		m.target = ids[m.pos]
		v = m.data.Entries[m.target]
		if !m.notes {
			v.Group = groupOf(v)
		}
	}
	m.overview = false
	m.form = true
	m.parentID = v.ParentID
	m.initialParent = v.ParentID
	m.draft = rowsFor(v)
	if newCard && !m.notes {
		m.draft = append(m.draft, vault.Field{})
	}
	m.original = slices.Clone(m.draft)
	if !newCard && m.notes {
		m.focus(3, false)
	} else if !newCard && len(m.draft) > firstCustom {
		m.focus(firstCustom, m.draft[firstCustom].Label == "")
	} else {
		m.focus(0, false)
	}
	m.scroll = 0
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case *releaseUpdate:
		m.update = k
	case tea.WindowSizeMsg:
		m.width = k.Width
		m.height = k.Height
		m.scroll = 0
	case tick:
		if time.Since(m.last) >= idleTimeout {
			return m, tea.Quit
		}
		return m, m.idleTimer()
	case tea.KeyMsg:
		if m.width < 40 || m.height < 18 {
			if !k.Paste && k.Type == tea.KeyEsc && (!m.form || !m.dirty()) {
				return m, tea.Quit
			}
			return m, nil
		}
		if time.Since(m.last) >= idleTimeout {
			return m, tea.Quit
		}
		m.last = time.Now()
		m.status = ""
		if m.discard {
			if !k.Paste && k.String() == "y" {
				m.closeCard()
			}
			m.discard = false
			return m, nil
		}
		if m.confirm == "update" {
			if !k.Paste && k.String() == "y" {
				m.approvedUpdate = m.update
				return m, tea.Quit
			}
			m.confirm, m.update = "", nil
			return m, nil
		}
		if m.confirm != "" {
			if !k.Paste && k.String() == "y" {
				m.remove()
			}
			m.confirm = ""
			return m, nil
		}
		if m.links != nil {
			m.linkKey(k)
			return m, nil
		}
		if m.picker != "" {
			if !k.Paste {
				m.choose(k)
			}
			return m, nil
		}
		if m.form || m.search || m.creatingSpace {
			m.input(k)
			return m, nil
		}
		if k.Paste {
			return m, nil
		}
		ids := m.matches()
		switch k.String() {
		case "q":
			return m, tea.Quit
		case "u":
			if m.update != nil {
				m.confirm = "update"
			}
		case "tab", "1", "2":
			m.notes = k.String() == "2" || k.String() == "tab" && !m.notes
			m.query = ""
			m.group = ""
			m.tag = ""
			m.overview = false
			m.reset()
			if !m.notes {
				m.showSpaces()
			}
		case "esc", "left", "shift+left":
			if m.query != "" || m.tag != "" {
				m.query = ""
				m.tag = ""
				m.reset()
			} else if !m.notes && !m.overview {
				m.showSpaces()
			} else if k.Type == tea.KeyEsc {
				return m, tea.Quit
			}
		case "right", "enter":
			if m.overview {
				if m.group != "" {
					m.overview = false
					m.reset()
				} else {
					m.status = "Press s to create a space"
				}
			} else {
				m.open(false)
			}
		case "t":
			m.picker = "filter"
			m.pick = slices.Index(*tagList(&m.data, m.notes), m.tag) + 1
		case "/":
			m.reset()
			m.search = true
			m.previousQuery = m.query
			m.cursor = utf8.RuneCountInString(m.query)
		case "up", "down", "k", "j":
			delta := 1
			if k.String() == "up" || k.String() == "k" {
				delta = -1
			}
			if m.overview {
				if n := len(m.data.Spaces); n > 0 {
					i := slices.Index(m.data.Spaces, m.group)
					m.group = m.data.Spaces[(i+n+delta)%n]
				}
			} else {
				m.pos = max(0, min(len(ids)-1, m.pos+delta))
			}
			m.scroll = 0
		case "pgdown":
			layout := m.layout()
			limit := len(ids)
			if !m.overview && len(ids) > 0 {
				v := m.data.Entries[ids[m.pos]]
				lines, _ := m.renderRows(rowsFor(v), v.ParentID, layout.detail)
				limit = len(lines)
			}
			m.scroll = min(m.scroll+max(1, layout.rows-2), max(0, limit-layout.rows))
		case "pgup":
			m.scroll = max(0, m.scroll-max(1, m.layout().rows-2))
		case "s":
			if m.overview {
				m.creatingSpace = true
				m.spaceName = ""
				m.cursor = 0
			}
		case "n":
			m.open(true)
		case "e":
			if !m.overview {
				m.open(false)
			}
		case "d", "delete":
			if m.overview {
				if m.occupied() {
					m.status = "Space is not empty"
				} else if m.group != "" {
					m.confirm = "space"
				}
			} else if len(ids) > 0 {
				m.confirm = "card"
			}
		}
	}
	return m, nil
}
