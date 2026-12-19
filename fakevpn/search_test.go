package fakevpn

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/marrasen/veil/search"
)

// A search reaches its site through the tunnel, from the tunnel's address,
// and reaches nothing once the tunnel is closed.
func TestSearchThroughTunnel(t *testing.T) {
	search.AllowHTTP = true
	defer func() { search.AllowHTTP = false }()
	srv, tun := up(t)
	asked := make(chan string, 4)
	srv.Handle("/search", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.RemoteAddr
		_, _ = w.Write([]byte(`[{"n":"Night Ferry","h":"` + strings.Repeat("a", 40) + `","s":3}]`))
	}))
	s := search.Source{Name: "Made up", URL: "http://" + ServerIP.String() + "/search?q={query}",
		Fields: search.Fields{Name: "n", Hash: "h", Seeders: "s"}}
	c := search.Client(tun.HTTPClient(5 * time.Second))
	hits, err := search.Ask(context.Background(), c, s, "night ferry")
	if err != nil || len(hits) != 1 {
		t.Fatalf("%+v %v", hits, err)
	}
	if from := <-asked; !strings.HasPrefix(from, ClientIP.String()+":") {
		t.Errorf("asked from %s, not through the tunnel", from)
	}
	// Trying a site whose answer Veil wasn't told how to read goes the same
	// way.
	srv.Handle("/new", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.RemoteAddr
		_, _ = w.Write([]byte(`{"rows":[{"title":"Night Ferry","info_hash":"` + strings.Repeat("a", 40) + `","seeders":3}]}`))
	}))
	got, err := search.Try(context.Background(), c, search.Source{URL: "http://" + ServerIP.String() + "/new?q={query}"}, "night")
	if err != nil || len(got.Hits) != 1 || got.Source.Results != "rows" {
		t.Errorf("trying a site: %+v %v", got, err)
	}
	if from := <-asked; !strings.HasPrefix(from, ClientIP.String()+":") {
		t.Errorf("tried from %s, not through the tunnel", from)
	}
	c.CloseIdleConnections()
	tun.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := search.Ask(ctx, c, s, "night ferry"); err == nil || len(asked) != 0 {
		t.Errorf("searched without the tunnel: %v", err)
	}
}
