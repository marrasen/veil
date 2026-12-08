//go:build !windows

package settings

// Elsewhere than Windows the settings file is readable by its owner only
// (it is written with mode 0600), and the key is stored as it is.

func seal(b []byte) ([]byte, error)   { return b, nil }
func unseal(b []byte) ([]byte, error) { return b, nil }
