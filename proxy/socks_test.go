package proxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A browser-like client through the proxy reaches a server the dialer
// reaches, with the host name passed on as it was, not looked up.
func TestConnectByName(t *testing.T) {
	backend := httptestServer(t, "hello through the tunnel")
	var asked string
	s, err := Listen(0, func(ctx context.Context, network, address string) (net.Conn, error) {
		asked = address
		var d net.Dialer
		return d.DialContext(ctx, "tcp", backend)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	pu, _ := url.Parse("socks5h://" + s.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	resp, err := client.Get("http://example.invalid/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "hello through the tunnel" {
		t.Errorf("body = %q", body)
	}
	if asked != "example.invalid:80" {
		t.Errorf("dialer asked for %q; the name must reach the tunnel unresolved", asked)
	}
	client.CloseIdleConnections()
	st := s.Stats()
	if st.Served != 1 || st.Failed != 0 || st.Up == 0 || st.Down < int64(len("hello through the tunnel")) {
		t.Errorf("stats = %+v; want one served request with bytes both ways", st)
	}
}

// With no tunnel, the browser gets an error, not a direct connection.
func TestNoTunnelRefuses(t *testing.T) {
	s, err := Listen(0, func(context.Context, string, string) (net.Conn, error) { return nil, ErrNoTunnel })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pu, _ := url.Parse("socks5h://" + s.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	_, err = client.Get("http://example.com/")
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("err = %v; want network unreachable", err)
	}
	if st := s.Stats(); st.Failed != 1 || st.Served != 0 {
		t.Errorf("stats = %+v; want one failed request", st)
	}
}

// Only the loopback address is listened on.
func TestLoopbackOnly(t *testing.T) {
	s, err := Listen(0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !strings.HasPrefix(s.Addr(), "127.0.0.1:") {
		t.Fatalf("listens on %s", s.Addr())
	}
}

func httptestServer(t *testing.T, body string) string {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) })}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return l.Addr().String()
}
