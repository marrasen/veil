//go:build !windows

package procnet

import (
	"errors"
	"net"
)

// Owner is known on Windows only.
func Owner(net.Conn) (string, error) { return "", errors.New("not supported here") }
