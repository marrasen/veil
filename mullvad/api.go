// Package mullvad talks to Mullvad's API, as the Mullvad app does: it
// logs in with an account number, registers this computer's WireGuard
// key as a device, and lists the servers.
//
// Before the tunnel is up there is no other way to reach the API than the
// computer's own connection, so Direct makes a client for that: it looks
// up api.mullvad.net through the computer's DNS server, which tells the
// internet provider that this computer talks to Mullvad. The WireGuard
// packets that follow say as much. Every call after the first connection
// goes through the tunnel instead.
package mullvad

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const apiBase = "https://api.mullvad.net"

// Direct is an HTTP client on the computer's own connection, for the
// calls made before the tunnel is up. It looks names up with its own
// resolver, apart from the process's, which sends every lookup through
// the tunnel.
func Direct() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Resolver: &net.Resolver{PreferGo: true}}
	return &http.Client{
		Timeout:   20 * time.Second,
		Transport: &http.Transport{Proxy: nil, DialContext: d.DialContext, ForceAttemptHTTP2: true},
	}
}

// Error is an error the API answered with, such as MAX_DEVICES_REACHED.
type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string {
	switch e.Code {
	case "INVALID_ACCOUNT":
		return "Mullvad doesn't know that account number"
	case "MAX_DEVICES_REACHED":
		return "this account already has five devices"
	case "INVALID_ACCESS_TOKEN":
		return "the login has expired"
	}
	if e.Code != "" {
		return fmt.Sprintf("Mullvad answered %s (%d)", e.Code, e.Status)
	}
	return fmt.Sprintf("Mullvad answered %d %s", e.Status, http.StatusText(e.Status))
}

// IsCode reports whether err is an API error with code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

func call(ctx context.Context, c *http.Client, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "mullvad-app")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Code string `json:"code"`
			Type string `json:"type"`
		}
		_ = json.Unmarshal(b, &e)
		code := e.Code
		if code == "" && e.Type != "about:blank" {
			code = e.Type
		}
		return &Error{Status: resp.StatusCode, Code: code}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// CleanAccount takes an account number as typed, with spaces or dashes.
func CleanAccount(s string) (string, error) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-':
		default:
			return "", errors.New("an account number has only digits")
		}
	}
	if b.Len() != 16 {
		return "", fmt.Errorf("an account number has 16 digits; this has %d", b.Len())
	}
	return b.String(), nil
}

// Login trades an account number for an access token.
func Login(ctx context.Context, c *http.Client, account string) (string, error) {
	var out struct {
		Token string `json:"access_token"`
	}
	err := call(ctx, c, http.MethodPost, "/auth/v1/token", "", map[string]string{"account_number": account}, &out)
	if err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", errors.New("Mullvad gave no access token")
	}
	return out.Token, nil
}

// Device is a computer registered on the account.
type Device struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	PubKey  string    `json:"pubkey"`
	Created time.Time `json:"created"`
	// IPv4 is the device's address inside the tunnel. Only the answer to
	// a new device carries it.
	IPv4 string `json:"ipv4_address,omitempty"`
}

// Key is a WireGuard key pair.
type Key struct {
	Private, Public [32]byte
}

// NewKey makes a WireGuard key pair.
func NewKey() (Key, error) {
	var k Key
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return k, err
	}
	copy(k.Private[:], priv.Bytes())
	copy(k.Public[:], priv.PublicKey().Bytes())
	return k, nil
}

// PublicBase64 is the public key as WireGuard writes it.
func (k Key) PublicBase64() string { return base64.StdEncoding.EncodeToString(k.Public[:]) }

// AddDevice registers key's public half on the account.
func AddDevice(ctx context.Context, c *http.Client, token string, key Key) (Device, error) {
	var d Device
	err := call(ctx, c, http.MethodPost, "/accounts/v1/devices", token,
		map[string]any{"pubkey": key.PublicBase64(), "hijack_dns": false}, &d)
	return d, err
}

// Devices lists the account's devices.
func Devices(ctx context.Context, c *http.Client, token string) ([]Device, error) {
	var ds []Device
	err := call(ctx, c, http.MethodGet, "/accounts/v1/devices", token, nil, &ds)
	return ds, err
}

// RemoveDevice takes a device off the account. Its key stops working.
func RemoveDevice(ctx context.Context, c *http.Client, token, id string) error {
	return call(ctx, c, http.MethodDelete, "/accounts/v1/devices/"+id, token, nil, nil)
}

// DeviceIPv4 reads the device's tunnel address, as "10.64.1.2/32".
func (d Device) DeviceIPv4() (netip.Addr, error) {
	s := d.IPv4
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Addr(), nil
	}
	return netip.ParseAddr(s)
}
