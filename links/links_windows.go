// Package links makes Veil the program that opens magnet links and
// .torrent files, for the current Windows user only. It needs no admin
// rights: everything goes under HKEY_CURRENT_USER.
package links

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	magnetProg  = "Veil.Magnet"
	torrentProg = "Veil.Torrent"
	capsKey     = `Software\Veil\Capabilities`
)

// root is where the keys go; tests point it elsewhere.
var root = `Software`

func classes() string { return root + `\Classes` }

func command(exe string) string { return `"` + exe + `" "%1"` }

// Register makes exe open magnet links and .torrent files. Where the user
// once picked another program for them in Windows, Windows keeps that
// choice, and Status says so: only the user can change it, in Settings.
func Register(exe string) error {
	type value struct{ key, name, data string }
	c := classes()
	icon := exe + ",0"
	vals := []value{
		// The magnet: scheme itself, for when no program was picked.
		{c + `\magnet`, "", "URL:Magnet link"},
		{c + `\magnet`, "URL Protocol", ""},
		{c + `\magnet\DefaultIcon`, "", icon},
		{c + `\magnet\shell\open\command`, "", command(exe)},
		// Veil's own kinds, which Settings offers in its list.
		{c + `\` + magnetProg, "", "Magnet link"},
		{c + `\` + magnetProg, "URL Protocol", ""},
		{c + `\` + magnetProg + `\DefaultIcon`, "", icon},
		{c + `\` + magnetProg + `\shell\open\command`, "", command(exe)},
		{c + `\` + torrentProg, "", "Torrent file"},
		{c + `\` + torrentProg + `\DefaultIcon`, "", icon},
		{c + `\` + torrentProg + `\shell\open\command`, "", command(exe)},
		{c + `\.torrent`, "", torrentProg},
		{c + `\.torrent\OpenWithProgids`, torrentProg, ""},
		{c + `\Applications\` + filepath.Base(exe) + `\shell\open\command`, "", command(exe)},
		// What Settings → Default apps shows for Veil.
		{root + `\Veil\Capabilities`, "ApplicationName", "Veil"},
		{root + `\Veil\Capabilities`, "ApplicationDescription", "Private downloads through Mullvad VPN"},
		{root + `\Veil\Capabilities\FileAssociations`, ".torrent", torrentProg},
		{root + `\Veil\Capabilities\URLAssociations`, "magnet", magnetProg},
		{root + `\RegisteredApplications`, "Veil", root + `\Veil\Capabilities`},
	}
	for _, v := range vals {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, v.key, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = k.SetStringValue(v.name, v.data)
		k.Close()
		if err != nil {
			return err
		}
	}
	changed()
	return nil
}

// Unregister undoes Register, leaving what other programs set alone.
func Unregister(exe string) error {
	c := classes()
	for _, k := range []string{c + `\magnet`, c + `\.torrent`} {
		if !ours(k, exe) {
			continue
		}
		if k == c+`\.torrent` {
			if key, err := registry.OpenKey(registry.CURRENT_USER, k, registry.SET_VALUE); err == nil {
				_ = key.DeleteValue("")
				key.Close()
			}
			continue
		}
		deleteTree(k)
	}
	if key, err := registry.OpenKey(registry.CURRENT_USER, c+`\.torrent\OpenWithProgids`, registry.SET_VALUE); err == nil {
		_ = key.DeleteValue(torrentProg)
		key.Close()
	}
	if key, err := registry.OpenKey(registry.CURRENT_USER, root+`\RegisteredApplications`, registry.SET_VALUE); err == nil {
		_ = key.DeleteValue("Veil")
		key.Close()
	}
	deleteTree(c + `\` + magnetProg)
	deleteTree(c + `\` + torrentProg)
	deleteTree(c + `\Applications\` + filepath.Base(exe))
	deleteTree(root + `\Veil`)
	changed()
	return nil
}

// ours says whether the class key k opens with exe.
func ours(k, exe string) bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, k+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		key, err = registry.OpenKey(registry.CURRENT_USER, k, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		prog, _, _ := key.GetStringValue("")
		key.Close()
		return prog == torrentProg
	}
	defer key.Close()
	cmd, _, _ := key.GetStringValue("")
	return strings.EqualFold(cmd, command(exe))
}

func deleteTree(path string) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err == nil {
		subs, _ := key.ReadSubKeyNames(-1)
		key.Close()
		for _, s := range subs {
			deleteTree(path + `\` + s)
		}
	}
	_ = registry.DeleteKey(registry.CURRENT_USER, path)
}

// Status says whether Windows opens magnet links and .torrent files with
// exe, as it would for a browser that hands them over.
func Status(exe string) (magnet, torrent bool) {
	return opensWith("magnet", exe), opensWith(".torrent", exe)
}

var (
	shlwapi              = windows.NewLazySystemDLL("shlwapi.dll")
	procAssocQueryString = shlwapi.NewProc("AssocQueryStringW")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify   = shell32.NewProc("SHChangeNotify")
)

const (
	assocfNone         = 0
	assocstrExecutable = 2
	shcneAssocChanged  = 0x08000000
	shcnfIDList        = 0
)

func opensWith(what, exe string) bool {
	got, err := assocExecutable(what)
	if err != nil {
		return false
	}
	want, err1 := filepath.Abs(exe)
	have, err2 := filepath.Abs(got)
	return err1 == nil && err2 == nil && strings.EqualFold(filepath.Clean(want), filepath.Clean(have))
}

func assocExecutable(what string) (string, error) {
	assoc, err := syscall.UTF16PtrFromString(what)
	if err != nil {
		return "", err
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	buf := make([]uint16, windows.MAX_PATH*2)
	n := uint32(len(buf))
	hr, _, _ := procAssocQueryString.Call(assocfNone, assocstrExecutable,
		uintptr(unsafe.Pointer(assoc)), uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if hr != 0 {
		return "", errors.New("no program opens " + what)
	}
	return windows.UTF16ToString(buf[:n]), nil
}

func changed() {
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}

// SettingsURI opens Windows's Default apps page on Veil, where the user
// picks it for what another program holds.
const SettingsURI = "ms-settings:defaultapps?registeredAppUser=Veil"
