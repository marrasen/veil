// Package settings keeps Veil's settings between runs, in the user's
// application data folder. All of them are stored sealed to the Windows
// user (DPAPI): another user of the computer, or a copy of the file on
// another computer, cannot read them. With a PIN or password set, they
// are encrypted with it first, so this Windows user can't read them
// without it either (see Lock).
package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/marrasen/veil/search"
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
	// DownloadsKey is the key the list of downloads is encrypted with. A
	// new PIN or password leaves it as it is.
	DownloadsKey []byte `json:"downloads_key,omitempty"`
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
	// Sealed is how an earlier Veil stored Secrets. The rest of its
	// settings were in the clear.
	Sealed []byte `json:"sealed,omitempty"`
	// OldSealed is how a still earlier one stored a configuration file.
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

	// Sites are the search sites the user imported, and Favorites the
	// searches they keep.
	Sites     []search.Source `json:"sites,omitempty"`
	Favorites []string        `json:"favorites,omitempty"`
	// Prefer4K has the search page recommend 2160p before 1080p.
	Prefer4K bool `json:"prefer_4k,omitempty"`
	// PreferMP3 has it recommend MP3 before FLAC.
	PreferMP3 bool `json:"prefer_mp3,omitempty"`

	// Notes are the user's lists of things to look for.
	Notes []NoteList `json:"notes,omitempty"`

	// Table is how the list of downloads shows.
	Table Table `json:"table,omitzero"`
}

// Table is how a table shows: the column it is sorted by, with the largest
// first when Desc is set, and the columns hidden.
type Table struct {
	Sort   string   `json:"sort,omitempty"`
	Desc   bool     `json:"desc,omitempty"`
	Hidden []string `json:"hidden,omitempty"`
}

// Clone copies s, so the copy can be read on another goroutine.
func (s Settings) Clone() Settings {
	s.Folders = slices.Clone(s.Folders)
	s.Sites, s.Favorites = slices.Clone(s.Sites), slices.Clone(s.Favorites)
	s.Table.Hidden = slices.Clone(s.Table.Hidden)
	s.Notes = CloneNotes(s.Notes)
	return s
}

// MaxFavorites is the most searches Veil keeps.
const MaxFavorites = 100

// FavoriteIndex is where words is in Favorites, or -1.
func (s Settings) FavoriteIndex(words string) int {
	return slices.IndexFunc(s.Favorites, func(f string) bool { return strings.EqualFold(f, words) })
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

// ErrLocked says the settings take a PIN or password: see Unlock.
var ErrLocked = errors.New("Veil is locked")

// stored is the settings file. Vault is an envelope, sealed to the
// Windows user. The whole envelope is: with what it takes to check a
// PIN in the clear, whoever copied the file could try every PIN there is.
type stored struct {
	Version int    `json:"version"`
	Vault   []byte `json:"vault"`
}

const version = 2

// envelope holds the settings: in Plain, or in Locked, encrypted with
// the user's PIN or password.
type envelope struct {
	Plain  json.RawMessage `json:"plain,omitempty"`
	Locked *crypted        `json:"locked,omitempty"`
}

// everything is the settings with their secrets.
type everything struct {
	Settings
	Secrets Secrets `json:"secrets"`
}

func marshalAll(s Settings) ([]byte, error) {
	s.Sealed, s.OldSealed = nil, nil
	return json.Marshal(everything{Settings: s, Secrets: s.Secrets})
}

func unmarshalAll(b []byte) (Settings, error) {
	var e everything
	if err := json.Unmarshal(b, &e); err != nil {
		return Settings{}, err
	}
	e.Settings.Secrets = e.Secrets
	return e.Settings, nil
}

// Load reads the settings. ok is false until Veil has been set up. With
// a PIN or password set it returns ErrLocked.
func Load() (s Settings, ok bool, err error) {
	defer s.fill()
	b, err := readFile()
	if errors.Is(err, fs.ErrNotExist) {
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	env, old, err := openFile(b)
	switch {
	case err != nil:
		return s, false, err
	case old:
		if s, err = loadOld(b); err != nil {
			return s, false, err
		}
		s.fill()
		// Encrypt at once what the earlier Veil left in the clear.
		_ = Save(s, nil)
		return s, s.Configured(), nil
	case env.Locked != nil:
		return s, false, ErrLocked
	}
	if s, err = unmarshalAll(env.Plain); err != nil {
		return s, false, err
	}
	s.fill()
	return s, s.Configured(), nil
}

// Unlock reads settings that take a PIN or password, and returns the
// lock to save them with. ErrWrongPassword says it was the wrong one.
func Unlock(password string) (Settings, *Lock, error) {
	b, err := readFile()
	if err != nil {
		return Settings{}, nil, err
	}
	env, _, err := openFile(b)
	if err != nil {
		return Settings{}, nil, err
	}
	if env.Locked == nil {
		return Settings{}, nil, errors.New("the settings aren't locked")
	}
	plain, l, err := decrypt("settings", *env.Locked, password)
	if err != nil {
		return Settings{}, nil, err
	}
	s, err := unmarshalAll(plain)
	if err != nil {
		return Settings{}, nil, err
	}
	s.fill()
	return s, l, nil
}

func readFile() ([]byte, error) {
	path, err := file()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

var errSealed = errors.New("the saved VPN key can't be read by this Windows user; set Veil up again")

// openFile takes Windows' encryption off the settings file. old says an
// earlier Veil wrote it: see loadOld.
func openFile(b []byte) (env envelope, old bool, err error) {
	var f stored
	if err := json.Unmarshal(b, &f); err != nil {
		return env, false, err
	}
	if f.Version > version {
		return env, false, errors.New("the settings were saved by a newer Veil; update this one")
	}
	if f.Version < version {
		return env, true, nil
	}
	plain, err := unseal(f.Vault)
	if err != nil {
		return env, false, errSealed
	}
	if err := json.Unmarshal(plain, &env); err != nil {
		return env, false, err
	}
	if env.Locked == nil && env.Plain == nil {
		return env, false, errors.New("the settings file is damaged")
	}
	return env, false, nil
}

// loadOld reads the settings as an earlier Veil wrote them: in the
// clear, but for the sealed secrets.
func loadOld(b []byte) (Settings, error) {
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	switch {
	case len(s.Sealed) > 0:
		plain, err := unseal(s.Sealed)
		if err != nil {
			return s, errSealed
		}
		if err := json.Unmarshal(plain, &s.Secrets); err != nil {
			return s, err
		}
	case len(s.OldSealed) > 0:
		plain, err := unseal(s.OldSealed)
		if err == nil {
			s.WireGuard = string(plain)
		}
	}
	s.Sealed, s.OldSealed = nil, nil
	return s, nil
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

// Save writes the settings, encrypted with l unless it is nil.
func Save(s Settings, l *Lock) error {
	plain, err := marshalAll(s)
	if err != nil {
		return err
	}
	env := envelope{Plain: plain}
	if l != nil {
		c := l.encrypt("settings", plain)
		env = envelope{Locked: &c}
	}
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	sealed, err := seal(b)
	if err != nil {
		return err
	}
	if b, err = json.MarshalIndent(stored{Version: version, Vault: sealed}, "", "  "); err != nil {
		return err
	}
	path, err := file()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return WriteFile(path, b)
}

// Delete deletes the settings, as when the PIN is forgotten, and
// returns those Veil starts with.
func Delete() (Settings, error) {
	var s Settings
	s.fill()
	path, err := file()
	if err != nil {
		return s, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return s, err
	}
	return s, nil
}
