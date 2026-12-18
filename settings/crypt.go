package settings

import (
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// Encrypting with a PIN or password. Argon2id turns it into a key, slowly
// and with a lot of memory, so that guessing is slow too, and
// XChaCha20-Poly1305 encrypts with that key and notices any change.

// ErrWrongPassword says the PIN or password doesn't open what it was
// tried on. A damaged file looks the same.
var ErrWrongPassword = errors.New("wrong PIN or password")

// cost is how much work Argon2id does for new keys. A test lowers it.
var cost = kdf{Time: 3, Memory: 128 << 10, Threads: 4}

// The most work a file may ask for, so a made-up one can't freeze the
// computer.
const (
	maxTime   = 16
	maxMemory = 512 << 10 // KiB
)

// kdf is how a key is made from a password. It is stored beside what
// the key encrypts; nothing in it is secret.
type kdf struct {
	Salt    []byte `json:"salt"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory_kib"`
	Threads uint8  `json:"threads"`
}

func newKDF() kdf {
	k := cost
	k.Salt = make([]byte, 16)
	_, _ = rand.Read(k.Salt) // never fails
	return k
}

func (k kdf) key(password string) ([]byte, error) {
	if len(k.Salt) < 16 || k.Time < 1 || k.Time > maxTime || k.Memory < 8 || k.Memory > maxMemory || k.Threads < 1 {
		return nil, errors.New("the encrypted data is damaged")
	}
	return argon2.IDKey([]byte(password), k.Salt, k.Time, k.Memory, k.Threads, chacha20poly1305.KeySize), nil
}

// crypted is encrypted data and what it takes, with the password, to
// open it.
type crypted struct {
	KDF   kdf    `json:"kdf"`
	Nonce []byte `json:"nonce"`
	Data  []byte `json:"data"`
}

// bound is what the encryption vouches for besides the data: its use,
// so a backup can't pass for the settings, and the kdf.
func bound(use string, k kdf) []byte {
	return fmt.Appendf(nil, "veil %s\n%x %d %d %d", use, k.Salt, k.Time, k.Memory, k.Threads)
}

// Lock is the key made from the user's PIN or password, held in memory
// while Veil is unlocked so it can save. A nil *Lock is no lock.
type Lock struct {
	kdf  kdf
	key  []byte
	aead cipher.AEAD
}

// NewLock makes a lock from a PIN or password. It takes a moment, by
// design.
func NewLock(password string) (*Lock, error) { return openLock(newKDF(), password) }

func openLock(k kdf, password string) (*Lock, error) {
	key, err := k.key(password)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	return &Lock{kdf: k, key: key, aead: aead}, nil
}

// Matches says password is the lock's. It takes as long as NewLock.
func (l *Lock) Matches(password string) bool {
	key, err := l.kdf.key(password)
	return err == nil && subtle.ConstantTimeCompare(key, l.key) == 1
}

func (l *Lock) encrypt(use string, plain []byte) crypted {
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	_, _ = rand.Read(nonce) // never fails
	return crypted{KDF: l.kdf, Nonce: nonce, Data: l.aead.Seal(nil, nonce, plain, bound(use, l.kdf))}
}

// decrypt opens c with password, and returns the lock it took.
func decrypt(use string, c crypted, password string) ([]byte, *Lock, error) {
	l, err := openLock(c.KDF, password)
	if err != nil {
		return nil, nil, err
	}
	if len(c.Nonce) != chacha20poly1305.NonceSizeX {
		return nil, nil, errors.New("the encrypted data is damaged")
	}
	plain, err := l.aead.Open(nil, c.Nonce, c.Data, bound(use, c.KDF))
	if err != nil {
		return nil, nil, ErrWrongPassword
	}
	return plain, l, nil
}
