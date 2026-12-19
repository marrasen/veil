package links

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	shcneUpdateItem = 0x00002000
	shcnfPath       = 0x0005
)

// RefreshIcons has Windows read the icon of the program at exe anew, and
// of the shortcuts to it. Windows keeps a copy of each icon, and goes on
// showing it after an update has put another program in the same place.
func RefreshIcons(exe string) {
	for _, p := range append([]string{exe}, shortcuts()...) {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if s, err := syscall.UTF16PtrFromString(p); err == nil {
			procSHChangeNotify.Call(shcneUpdateItem, shcnfPath, uintptr(unsafe.Pointer(s)), 0)
		}
	}
	changed()
}

// shortcuts are where a shortcut to Veil may be: the Start menu, the
// desktop, and pinned to the taskbar.
func shortcuts() []string {
	var out []string
	for _, at := range []struct {
		folder *windows.KNOWNFOLDERID
		under  string
	}{
		{windows.FOLDERID_Programs, ""},
		{windows.FOLDERID_Desktop, ""},
		{windows.FOLDERID_RoamingAppData, `Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar`},
	} {
		if dir, err := windows.KnownFolderPath(at.folder, 0); err == nil {
			out = append(out, filepath.Join(dir, at.under, "Veil.lnk"))
		}
	}
	return out
}
