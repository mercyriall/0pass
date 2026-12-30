package vault

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"filippo.io/age"
)

type Field struct {
	Label  string `json:"label"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

type Entry struct {
	ID       string  `json:"id,omitempty"`
	ParentID string  `json:"parentId,omitempty"`
	Group    string  `json:"group,omitempty"`
	Fields   []Field `json:"fields,omitempty"`
	IsNote   bool    `json:"isNote,omitempty"`
	URL      string  `json:"url,omitempty"`
	Email    string  `json:"email,omitempty"`
	Phone    string  `json:"phone,omitempty"`
	Tags     string  `json:"tags,omitempty"`
	Name     string  `json:"name"`
	Login    string  `json:"login"`
	Password string  `json:"password"`
	Note     string  `json:"note"`
}

type Data struct {
	Spaces       []string `json:"spaces"`
	PasswordTags []string `json:"passwordTags"`
	NoteTags     []string `json:"noteTags"`
	Version      int      `json:"version"`
	Entries      []Entry  `json:"entries"`
}

var ErrFormat = errors.New("invalid or unsupported vault format")

// CheckHeader catches accidental plaintext before Git updates the working tree.
// Authentication still requires Load with the master password.
func CheckHeader(r io.Reader) error {
	if _, err := age.ExtractHeader(r); err != nil {
		return errors.New("sync stopped: invalid age header")
	}
	return nil
}

func Load(path, key string) (Data, error) {
	var d Data
	f, err := os.Open(path)
	if err != nil {
		return d, err
	}
	defer f.Close()
	id, err := age.NewScryptIdentity(key)
	if err != nil {
		return d, err
	}
	r, err := age.Decrypt(f, id)
	if err != nil {
		return d, err
	}
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF || d.Version != 1 {
		return Data{}, ErrFormat
	}
	seen := make(map[string]bool)
	for _, entry := range d.Entries {
		if entry.ID == "" {
			continue
		}
		if seen[entry.ID] {
			return Data{}, ErrFormat
		}
		seen[entry.ID] = true
	}
	return d, nil
}

func Save(path, key string, d Data) error {
	recipient, err := age.NewScryptRecipient(key)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".saving-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = writeData(f, recipient, d)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func writeData(f *os.File, recipient age.Recipient, d Data) error {
	w, err := age.Encrypt(f, recipient)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(w).Encode(d); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	return f.Sync()
}
