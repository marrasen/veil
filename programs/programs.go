// Package programs tells files that Windows runs from those it opens.
// Films and shows hold none, so one in a download that should be a film
// is most likely malware.
package programs

import (
	"path"
	"strings"
)

var exts = map[string]bool{
	".exe": true, ".scr": true, ".com": true, ".pif": true, ".cpl": true,
	".msi": true, ".msp": true, ".msix": true, ".msixbundle": true, ".appx": true, ".appxbundle": true,
	".bat": true, ".cmd": true, ".ps1": true, ".vbs": true, ".vbe": true, ".js": true, ".jse": true,
	".wsf": true, ".wsh": true, ".hta": true, ".msc": true, ".jar": true, ".reg": true, ".lnk": true,
}

// Is says the file name is a program's, a script's or a shortcut's.
func Is(name string) bool {
	// Windows drops dots and spaces at the end of a name.
	return exts[strings.ToLower(path.Ext(strings.TrimRight(name, ". ")))]
}
