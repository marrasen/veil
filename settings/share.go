package settings

import (
	"encoding/json"
	"errors"

	"github.com/marrasen/veil/search"
)

// Share files: search sites in a file, to give to a friend. It holds
// nothing of who made it: no account, no favorites, no folders. A password
// is up to the user.

const shareKind = "veil search sites"

type shareFile struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	// Sites, or Box, which holds them encrypted with a password.
	Sites []search.Source `json:"sites,omitempty"`
	Box   *crypted        `json:"box,omitempty"`
}

// ErrNeedsPassword says a share file takes a password.
var ErrNeedsPassword = errors.New("the file has a password")

// Share writes sites to share, encrypted with password unless it is "".
func Share(sites []search.Source, password string) ([]byte, error) {
	out := make([]search.Source, len(sites))
	for i, s := range sites {
		// Which of them the user has switched off is their own business.
		s.Off = false
		out[i] = s
	}
	f := shareFile{Kind: shareKind, Version: 1, Sites: out}
	if password != "" {
		plain, err := json.Marshal(out)
		if err != nil {
			return nil, err
		}
		l, err := NewLock(password)
		if err != nil {
			return nil, err
		}
		box := l.encrypt("share", plain)
		f.Sites, f.Box = nil, &box
	}
	return json.MarshalIndent(f, "", "  ")
}

// ReadShare reads a share file and checks what is in it. Without the
// password it takes it returns ErrNeedsPassword, and with a wrong one
// ErrWrongPassword.
func ReadShare(b []byte, password string) ([]search.Source, error) {
	var f shareFile
	if json.Unmarshal(b, &f) != nil || f.Kind != shareKind {
		return nil, errors.New("that isn't a file of Veil search sites")
	}
	if f.Version > 1 {
		return nil, errors.New("that file was made by a newer Veil; update this one first")
	}
	if f.Box != nil {
		if password == "" {
			return nil, ErrNeedsPassword
		}
		plain, _, err := decrypt("share", *f.Box, password)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(plain, &f.Sites); err != nil {
			return nil, err
		}
	}
	for i := range f.Sites {
		f.Sites[i].Off = false
	}
	if err := search.CheckAll(f.Sites); err != nil {
		return nil, err
	}
	return f.Sites, nil
}
