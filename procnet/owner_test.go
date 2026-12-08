package procnet

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A connection this test opens to itself is owned by the test binary.
func TestOwnerIsThisProcess(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := net.Dial("tcp4", l.Addr().String())
		if err == nil {
			defer c.Close()
			buf := make([]byte, 1)
			c.Read(buf)
		}
	}()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := Owner(c)
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	if !strings.EqualFold(got, filepath.Base(exe)) {
		t.Fatalf("Owner = %q, want %q", got, filepath.Base(exe))
	}
}
