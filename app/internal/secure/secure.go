// Package secure holds the few cryptographic building blocks SRT Studio uses: random bytes,
// Argon2id, HKDF, AES-256-GCM and HMAC-SHA-256. Everything else builds on these.
package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"runtime/debug"

	"golang.org/x/crypto/argon2"
)

// KeySize is the size of every key: 256 bits.
const KeySize = 32

// NonceSize is the AES-GCM nonce size.
const NonceSize = 12

// ErrOpen means a sealed box did not open: a wrong key, or bytes changed outside the app.
var ErrOpen = errors.New("secure: the data did not open (wrong key or changed bytes)")

// Random returns n random bytes from the operating system. crypto/rand never fails on supported
// systems (since Go 1.24 it stops the program rather than return weak bytes).
func Random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

// Params are Argon2id settings. They are stored next to each hash so they can be raised later.
type Params struct {
	Time    uint32 `json:"t"`
	Memory  uint32 `json:"m"` // KiB
	Threads uint8  `json:"p"`
}

var (
	// Strong is used for the password and the answers (RFC 9106, second recommended option).
	Strong = Params{Time: 3, Memory: 64 * 1024, Threads: 4}
	// PIN is used for the PIN and so Wrap B. A PIN has only 6 digits, so each guess must cost
	// more: about 0.3 s on a fast desktop, 0.5-1 s on a laptop.
	PIN = Params{Time: 8, Memory: 256 * 1024, Threads: 4}
	// Light is used for the recovery code, which already has 120 random bits.
	Light = Params{Time: 1, Memory: 16 * 1024, Threads: 1}
	// Test keeps unit tests fast. Never used by the app.
	Test = Params{Time: 1, Memory: 64, Threads: 1}
)

// Hash runs Argon2id over input with salt and returns a 256-bit result.
//
// Argon2id fills Memory KiB (64 MiB for Strong, 256 MiB for PIN) with blocks made from the secret. They are garbage
// once it returns, and they are handed straight back to the OS: otherwise Go keeps them until its
// next collection, up to 2 minutes later, so the window would stay 64 MiB bigger after every PIN
// and the blocks would stay in RAM. The extra collection takes a few milliseconds.
func (p Params) Hash(input, salt []byte) []byte {
	k := argon2.IDKey(input, salt, p.Time, p.Memory, p.Threads, KeySize)
	if p.Memory >= 1024 {
		debug.FreeOSMemory()
	}
	return k
}

// Pepper mixes this computer's device secret into a typed secret before it is hashed. Without the
// device secret (kept in the OS keyring) a copy of the data file can't be used to test guesses.
func Pepper(deviceSecret []byte, label string, secret []byte) []byte {
	m := hmac.New(sha256.New, deviceSecret)
	m.Write([]byte("rc/pepper/v1/" + label))
	m.Write([]byte{0})
	m.Write(secret)
	return m.Sum(nil)
}

// Derive makes an independent 256-bit key from secret for one purpose, named by info (HKDF-SHA-256).
func Derive(secret, salt []byte, info string) []byte {
	k, err := hkdf.Key(sha256.New, secret, salt, info, KeySize)
	if err != nil {
		panic("secure: hkdf: " + err.Error()) // only for impossible lengths
	}
	return k
}

// Seal encrypts plaintext with AES-256-GCM. aad is authenticated but not encrypted: it binds the
// box to its place (which entry, which version), so a box can't be moved or swapped unnoticed.
func Seal(key, plaintext, aad []byte) (nonce, ciphertext []byte) {
	g := gcm(key)
	nonce = Random(NonceSize)
	return nonce, g.Seal(nil, nonce, plaintext, aad)
}

// Open decrypts a box made by Seal. It fails with ErrOpen for a wrong key or any changed byte.
func Open(key, nonce, ciphertext, aad []byte) ([]byte, error) {
	if len(nonce) != NonceSize {
		return nil, ErrOpen
	}
	pt, err := gcm(key).Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrOpen
	}
	return pt, nil
}

func gcm(key []byte) cipher.AEAD {
	if len(key) != KeySize {
		panic("secure: key must be 32 bytes")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		panic("secure: aes: " + err.Error())
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		panic("secure: gcm: " + err.Error())
	}
	return g
}

// MAC is HMAC-SHA-256 over parts, each prefixed with its length so that parts can't run together.
func MAC(key []byte, parts ...[]byte) []byte {
	m := hmac.New(sha256.New, key)
	var n [8]byte
	for _, p := range parts {
		binary.BigEndian.PutUint64(n[:], uint64(len(p)))
		m.Write(n[:])
		m.Write(p)
	}
	return m.Sum(nil)
}

// Equal compares two MACs or hashes in constant time.
func Equal(a, b []byte) bool { return hmac.Equal(a, b) }

// Wipe overwrites a secret in memory. Go may have copied it elsewhere, so this is a best effort:
// it shortens how long the secret stays readable, it does not guarantee it is gone.
func Wipe(bs ...[]byte) {
	for _, b := range bs {
		clear(b)
	}
}

// Sum256 is SHA-256 over parts, each length-prefixed like MAC.
func Sum256(parts ...[]byte) []byte {
	h := sha256.New()
	var n [8]byte
	for _, p := range parts {
		binary.BigEndian.PutUint64(n[:], uint64(len(p)))
		h.Write(n[:])
		h.Write(p)
	}
	return h.Sum(nil)
}
