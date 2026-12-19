//go:build !windows

package links

import "errors"

var errUnsupported = errors.New("opening links in Veil is set up on Windows only")

func Register(string) error      { return errUnsupported }
func Unregister(string) error    { return errUnsupported }
func Status(string) (bool, bool) { return false, false }
func RefreshIcons(string)        {}

const SettingsURI = ""
