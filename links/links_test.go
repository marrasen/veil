//go:build windows

package links

import (
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The test writes under a key of its own, never the real Classes.
func TestRegisterUnregister(t *testing.T) {
	root = `Software\VeilLinksTest`
	defer func() {
		deleteTree(root)
		root = `Software`
	}()
	exe := `C:\Some Folder\Veil.exe`
	if err := Register(exe); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, root+`\Classes\magnet\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	cmd, _, _ := k.GetStringValue("")
	k.Close()
	if want := `"C:\Some Folder\Veil.exe" "%1"`; cmd != want {
		t.Fatalf("command = %q, want %q", cmd, want)
	}
	if !ours(root+`\Classes\magnet`, exe) || !ours(root+`\Classes\.torrent`, exe) {
		t.Fatal("registered keys not seen as Veil's")
	}
	if ours(root+`\Classes\magnet`, `C:\Other\Veil.exe`) {
		t.Fatal("another exe seen as owner")
	}
	if err := Unregister(exe); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{`\Classes\magnet`, `\Classes\Veil.Magnet`, `\Classes\Veil.Torrent`, `\Veil`} {
		if k, err := registry.OpenKey(registry.CURRENT_USER, root+p, registry.QUERY_VALUE); err == nil {
			k.Close()
			t.Errorf("%s left behind", p)
		}
	}
}

func TestStatusReadsWindows(t *testing.T) {
	// Only that it answers; what is registered on this machine varies.
	m, tr := Status(`C:\nowhere\Veil.exe`)
	if m || tr {
		t.Fatal("a missing exe can't be the handler")
	}
}

func TestRefreshIcons(t *testing.T) {
	if n := len(shortcuts()); n != 3 {
		t.Fatalf("%d places for shortcuts, want 3", n)
	}
	// Only that Windows takes the calls; it doesn't answer them.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	RefreshIcons(exe)
}
