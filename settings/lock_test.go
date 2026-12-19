package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// home points Veil's folder at a temporary one, and makes keys cheap.
func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	old := cost
	cost = kdf{Time: 1, Memory: 64, Threads: 1}
	t.Cleanup(func() { cost = old })
	return filepath.Join(dir, "Veil", "settings.json")
}

func sample() Settings {
	s := Settings{Secrets: Secrets{Account: "1234567890123456", PrivateKey: "the-private-key", DownloadsKey: []byte("the-downloads-key")},
		Device: Device{ID: "id", Name: "brave cat", IPv4: "10.1.2.3"}, Location: "se-got", Relay: "se-got-wg-001",
		Staging: "/staging-folder", KeepTorrentFiles: true, Port: 30001, ProxyPort: 1081}
	s.AddFolder("/films-folder")
	return s
}

func same(t *testing.T, got, want Settings) {
	t.Helper()
	g, _ := marshalAll(got)
	w, _ := marshalAll(want)
	if !bytes.Equal(g, w) {
		t.Fatalf("got  %s\nwant %s", g, w)
	}
}

// openedVault is the file with Windows' encryption off, as someone with
// the user's Windows login could have it.
func openedVault(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f stored
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	plain, err := unseal(f.Vault)
	if err != nil {
		t.Fatal(err)
	}
	return plain
}

func TestLockedSettings(t *testing.T) {
	path := home(t)
	want := sample()
	l, err := NewLock("2468")
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(want, l); err != nil {
		t.Fatal(err)
	}
	vault := openedVault(t, path)
	for _, word := range []string{"1234567890123456", "the-private-key", "films-folder", "staging-folder", "se-got", "30001", "2468"} {
		if bytes.Contains(vault, []byte(word)) {
			t.Errorf("%q can be read without the PIN", word)
		}
	}
	s, ok, err := Load()
	if !errors.Is(err, ErrLocked) || ok || s.Account != "" || len(s.Folders) == 0 {
		t.Fatalf("Load = %+v, %v, %v; want ErrLocked and the defaults", s, ok, err)
	}
	if _, _, err := Unlock("2469"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("a wrong PIN gave %v", err)
	}
	got, l2, err := Unlock("2468")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got, want)
	if !l2.Matches("2468") || l2.Matches("2469") {
		t.Error("Matches is wrong")
	}

	// Saved with the lock unlocking gave, the PIN still opens it.
	got.Location = "no"
	if err := Save(got, l2); err != nil {
		t.Fatal(err)
	}
	if again, _, err := Unlock("2468"); err != nil || again.Location != "no" {
		t.Fatalf("after saving: %v, %v", again.Location, err)
	}

	// A new PIN shuts the old one out, and none loads without asking.
	l3, _ := NewLock("a better password")
	if err := Save(got, l3); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Unlock("2468"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("the old PIN gave %v", err)
	}
	if err := Save(got, nil); err != nil {
		t.Fatal(err)
	}
	s, ok, err = Load()
	if err != nil || !ok {
		t.Fatalf("with the lock off: %v, %v", ok, err)
	}
	same(t, s, got)
}

func TestSavesDiffer(t *testing.T) {
	path := home(t)
	l, _ := NewLock("2468")
	_ = Save(sample(), l)
	a := openedVault(t, path)
	_ = Save(sample(), l)
	if bytes.Equal(a, openedVault(t, path)) {
		t.Error("two saves are alike: the nonce is reused")
	}
}

// An earlier Veil's settings, in the clear but for the secrets, come
// through whole and are rewritten at once.
func TestOldFileEncrypted(t *testing.T) {
	path := home(t)
	want := sample()
	secrets, _ := json.Marshal(want.Secrets)
	old := want
	old.Sealed, _ = seal(secrets)
	b, _ := json.Marshal(old)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, ok, err := Load()
		if err != nil || !ok {
			t.Fatalf("Load: %v, %v", ok, err)
		}
		same(t, s, want)
		b, _ = os.ReadFile(path)
		if bytes.Contains(b, []byte("films-folder")) {
			t.Fatal("the folders are still in the clear")
		}
	}
}

func TestTampered(t *testing.T) {
	home(t)
	l, _ := NewLock("2468")
	c := l.encrypt("settings", []byte("hello"))
	if _, _, err := decrypt("backup", c, "2468"); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("opened for another use: %v", err)
	}
	c.Data[0] ^= 1
	if _, _, err := decrypt("settings", c, "2468"); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("changed data opened: %v", err)
	}
	c.KDF.Memory = 1 << 30
	if _, _, err := decrypt("settings", c, "2468"); err == nil {
		t.Error("a file may ask for a terabyte")
	}
	if _, _, err := decrypt("settings", crypted{}, "2468"); err == nil {
		t.Error("nothing opened")
	}
}

func TestBackup(t *testing.T) {
	home(t)
	s := sample()
	s.WireGuard = "a-wireguard-file"
	b, err := Backup(s, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("films-folder")) || bytes.Contains(b, []byte("1234567890123456")) {
		t.Error("the backup is in the clear")
	}
	if _, err := ReadBackup(b, "wrong"); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("a wrong password gave %v", err)
	}
	got, err := ReadBackup(b, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if got.PrivateKey != "" || got.DownloadsKey != nil || got.WireGuard != "" || got.Device != (Device{}) {
		t.Error("the backup holds this computer's VPN key")
	}
	want := sample()
	want.PrivateKey, want.DownloadsKey, want.Device, want.Relay = "", nil, Device{}, ""
	same(t, got, want)
	for _, bad := range []string{"", "{}", "not json", `{"kind":"veil backup"}`} {
		if _, err := ReadBackup([]byte(bad), "x"); err == nil {
			t.Errorf("%q passed for a backup", bad)
		}
	}
}

func TestDelete(t *testing.T) {
	path := home(t)
	if _, err := Delete(); err != nil {
		t.Fatal(err)
	}
	_ = Save(sample(), nil)
	if s, err := Delete(); err != nil || s.Account != "" || len(s.Folders) == 0 {
		t.Fatalf("Delete = %+v, %v", s, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("the file is still there")
	}
}
