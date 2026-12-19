package fakevpn

import (
	"testing"
	"time"

	"github.com/marrasen/veil/engine"
)

// The tunnel may go before the engine that uses it. The torrent library
// would end the whole program over that.
func TestTunnelGoesFirst(t *testing.T) {
	_, tun := up(t)
	e, err := engine.New(tun, t.TempDir(), engine.NewKey(), "", 30004)
	if err != nil {
		t.Fatal(err)
	}
	tun.Close()
	time.Sleep(time.Second)
	closed := make(chan struct{})
	go func() { e.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("the engine doesn't close without its tunnel")
	}
}
