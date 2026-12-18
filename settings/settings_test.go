package settings

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadAndMigrate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir) // os.UserConfigDir on Windows
	t.Setenv("XDG_CONFIG_HOME", dir)

	// An earlier Veil's file: one folder, a sealed configuration file.
	sealed, err := seal([]byte("[Interface]\nPrivateKey = x\n"))
	if err != nil {
		t.Fatal(err)
	}
	old := `{"wireguard_sealed":"` + b64(sealed) + `","downloads":"D:\\Films","port":30000}`
	os.MkdirAll(filepath.Join(dir, "Veil"), 0o700)
	if err := os.WriteFile(filepath.Join(dir, "Veil", "settings.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, ok, err := Load()
	if err != nil || !ok {
		t.Fatalf("Load old: ok=%v err=%v", ok, err)
	}
	if s.WireGuard == "" || len(s.Folders) != 1 || s.Folders[0].Path != `D:\Films` || s.Folders[0].Name != "Films" || s.Port != 30000 {
		t.Fatalf("migrated = %+v", s)
	}

	s.AddFolder(`E:\Music`)
	s.Account, s.PrivateKey = "1234567890123456", "key"
	if err := Save(s, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "Veil", "settings.json"))
	for _, secret := range []string{"1234567890123456", "PrivateKey"} {
		if contains(string(b), secret) {
			t.Fatalf("settings file holds %q in the clear", secret)
		}
	}
	s2, ok, err := Load()
	if err != nil || !ok || s2.Account != s.Account || len(s2.Folders) != 2 || s2.Folder != `E:\Music` {
		t.Fatalf("reloaded = %+v ok=%v err=%v", s2, ok, err)
	}
	s2.RemoveFolder(`E:\Music`)
	if len(s2.Folders) != 1 || s2.Folder != `D:\Films` {
		t.Fatalf("after remove = %+v", s2.Folders)
	}
	s2.RemoveFolder(`D:\Films`)
	if len(s2.Folders) != 1 {
		t.Fatal("removed the last folder")
	}
}

func contains(s, sub string) bool { return len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0 }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
