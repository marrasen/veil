package settings

import (
	"encoding/json"
	"errors"
	"os"
)

// Backups: the settings in a file of their own, encrypted with a
// password, to keep or to take to another computer. Windows plays no
// part in its encryption, so the password is all that protects it.

// MinBackupPassword is the fewest characters a backup's password has.
const MinBackupPassword = 10

const backupKind = "veil backup"

type backupFile struct {
	Kind    string  `json:"kind"`
	Version int     `json:"version"`
	Box     crypted `json:"box"`
}

var errNotBackup = errors.New("that file isn't a Veil backup")

// Backup encrypts s with password. This computer's own VPN key stays out
// of it, and so does a WireGuard file, which holds one: two computers
// can't share a key. The list of downloads stays here, and its key too. The account number is in it.
func Backup(s Settings, password string) ([]byte, error) {
	s.PrivateKey, s.WireGuard = "", ""
	s.DownloadsKey = nil
	s.Device, s.Relay = Device{}, ""
	plain, err := marshalAll(s)
	if err != nil {
		return nil, err
	}
	l, err := NewLock(password)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(backupFile{Kind: backupKind, Version: 1, Box: l.encrypt("backup", plain)}, "", "  ")
}

// ReadBackup opens a backup. ErrWrongPassword says the password isn't
// the backup's.
func ReadBackup(b []byte, password string) (Settings, error) {
	var f backupFile
	if json.Unmarshal(b, &f) != nil || f.Kind != backupKind {
		return Settings{}, errNotBackup
	}
	if f.Version > 1 {
		return Settings{}, errors.New("that backup was made by a newer Veil; update this one first")
	}
	plain, _, err := decrypt("backup", f.Box, password)
	if err != nil {
		return Settings{}, err
	}
	s, err := unmarshalAll(plain)
	if err != nil {
		return Settings{}, err
	}
	s.fill()
	return s, nil
}

// WriteFile writes b to path whole or not at all, readable by its owner
// only.
func WriteFile(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
