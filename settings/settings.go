// Package settings keeps Veil's settings between runs, in the user's
// application data folder. The secrets (the account number and the
// WireGuard private key) are stored sealed to the Windows user (DPAPI):
// another user of the computer, or a copy of the file on another
// computer, cannot read them.
package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

// Secrets are the settings that are sealed.
type Secrets struct {
	// WireGuard is a configuration file's text, when Veil was set up
	// with a file.
	WireGuard string `json:"wireguard,omitempty"`
	// Account is the Mullvad account number, and PrivateKey this
	// device's key (base64), when Veil was set up by logging in.
	Account    string `json:"account,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`
}

// Device is this computer as registered on the Mullvad account.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	IPv4 string `json:"ipv4"`
}

// Folder is a place downloads can go.
type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Settings is everything Veil remembers.
type Settings struct {
	Secrets `json:"-"`
	// Sealed holds Secrets as stored.
	Sealed []byte `json:"sealed,omitempty"`
	// OldSealed is how an earlier Veil stored a configuration file.
	OldSealed []byte `json:"wireguard_sealed,omitempty"`

	Device Device `json:"device,omitzero"`
	// Location is where to connect ("se", "se-got" or a host name), and
	// Relay the server last used there. An empty Location with a
	// WireGuard file uses the file's server.
	Location string `json:"location,omitempty"`
	Relay    string `json:"relay,omitempty"`

	// Folders are where downloads can go, and Folder the one picked
	// last.
	Folders []Folder `json:"folders"`
	Folder  string   `json:"folder,omitempty"`
	// Downloads is the one folder of an earlier Veil.
	Downloads string `json:"downloads,omitempty"`

	// Port is the port inside the tunnel peers may connect to, and
	// ProxyPort where the browser proxy listens on 127.0.0.1.
	Port      int `json:"port"`
	ProxyPort int `json:"proxy_port"`

	// KeepTorrentFiles leaves a .torrent file where it was once Veil has
	// added it. Unset, Veil deletes the file: it keeps its own copy for
	// as long as the download is listed.
	KeepTorrentFiles bool `json:"keep_torrent_files,omitempty"`
	// Staging, when set, is where downloads go while they download.
	// Each moves to its folder once complete.
	Staging string `json:"staging,omitempty"`
	// IgnoreClipboard stops Veil offering magnet links it finds on the
	// clipboard when its window comes to the front.
	IgnoreClipboard bool `json:"ignore_clipboard,omitempty"`
}

// DefaultProxyPort is SOCKS's usual port.
const DefaultProxyPort = 1080

// Configured says Veil has a way to connect.
func (s Settings) Configured() bool {
	return s.WireGuard != "" || (s.PrivateKey != "" && s.Device.IPv4 != "")
}

// LoggedIn says Veil was set up with an account number.
func (s Settings) LoggedIn() bool { return s.Account != "" && s.PrivateKey != "" }

// Dir is the folder Veil keeps its settings and state in.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Veil"), nil
}

func file() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "settings.json"), nil
}

// DefaultDownloads is where downloads go until the user picks a folder.
func DefaultDownloads() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Veil downloads"
	}
	return filepath.Join(home, "Downloads", "Veil")
}

// Load reads the settings. ok is false until Veil has been set up.
func Load() (s Settings, ok bool, err error) {
	path, err := file()
	if err != nil {
		return s, false, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		s.fill()
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, false, err
	}
	switch {
	case len(s.Sealed) > 0:
		plain, err := unseal(s.Sealed)
		if err != nil {
			s.fill()
			return s, false, errors.New("the saved VPN key can't be read by this Windows user; set Veil up again")
		}
		if err := json.Unmarshal(plain, &s.Secrets); err != nil {
			return s, false, err
		}
	case len(s.OldSealed) > 0:
		plain, err := unseal(s.OldSealed)
		if err == nil {
			s.WireGuard = string(plain)
		}
	}
	s.fill()
	return s, s.Configured(), nil
}

// fill sets what is unset, and moves an earlier Veil's settings over.
func (s *Settings) fill() {
	if len(s.Folders) == 0 {
		d := s.Downloads
		if d == "" {
			d = DefaultDownloads()
		}
		s.Folders = []Folder{{Name: FolderName(d), Path: d}}
	}
	s.Downloads = ""
	if s.FolderIndex(s.Folder) < 0 {
		s.Folder = s.Folders[0].Path
	}
	if s.Port == 0 {
		s.Port = 20000 + rand.IntN(40000)
	}
	if s.ProxyPort == 0 {
		s.ProxyPort = DefaultProxyPort
	}
}

// FolderName names a folder after the last part of its path.
func FolderName(path string) string {
	n := filepath.Base(filepath.Clean(path))
	if n == "." || n == string(filepath.Separator) || n == "" {
		return path
	}
	return n
}

// FolderIndex is where path is in Folders, or -1.
func (s Settings) FolderIndex(path string) int {
	for i, f := range s.Folders {
		if strings.EqualFold(filepath.Clean(f.Path), filepath.Clean(path)) {
			return i
		}
	}
	return -1
}

// AddFolder adds path to the folders, if it isn't there, and picks it.
func (s *Settings) AddFolder(path string) {
	if s.FolderIndex(path) < 0 {
		name := FolderName(path)
		for _, f := range s.Folders {
			if strings.EqualFold(f.Name, name) {
				name = path
				break
			}
		}
		s.Folders = append(s.Folders, Folder{Name: name, Path: path})
	}
	s.Folder = path
}

// RemoveFolder takes path off the list. The last folder stays.
func (s *Settings) RemoveFolder(path string) {
	i := s.FolderIndex(path)
	if i < 0 || len(s.Folders) == 1 {
		return
	}
	s.Folders = append(s.Folders[:i], s.Folders[i+1:]...)
	if s.FolderIndex(s.Folder) < 0 {
		s.Folder = s.Folders[0].Path
	}
}

// Save writes the settings.
func Save(s Settings) error {
	plain, err := json.Marshal(s.Secrets)
	if err != nil {
		return err
	}
	sealed, err := seal(plain)
	if err != nil {
		return err
	}
	s.Sealed, s.OldSealed = sealed, nil
	path, err := file()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
