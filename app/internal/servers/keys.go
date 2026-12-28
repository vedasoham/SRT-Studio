package servers

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"srtstudio/internal/vault"
)

// KindKey is the vault kind of SSH keys kept in the vault (Keys & passwords).
const KindKey = "sshkey"

// SSHKey is a private key kept in the vault, encrypted with everything else. Its passphrase, if
// the file had one, was used once on import: the vault is what protects it now.
type SSHKey struct {
	Name    string `json:"name"`
	Type    string `json:"type"` // ssh-ed25519, ssh-rsa, ...
	FP      string `json:"fp"`   // SHA256:...
	Pub     string `json:"pub"`  // authorized_keys line
	PEM     string `json:"pem"`  // OpenSSH private key, not encrypted (the vault is)
	Created int64  `json:"created"`
}

// ErrNeedPassphrase: the key file is encrypted; ask for its passphrase.
var ErrNeedPassphrase = errors.New("this key file has a passphrase")

func keyOf(name string, signer any, comment string) (SSHKey, error) {
	sg, err := ssh.NewSignerFromKey(signer)
	if err != nil {
		return SSHKey{}, err
	}
	blk, err := ssh.MarshalPrivateKey(signer, comment)
	if err != nil {
		return SSHKey{}, err
	}
	pub := sg.PublicKey()
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		line += " " + comment
	}
	return SSHKey{Name: name, Type: pub.Type(), FP: ssh.FingerprintSHA256(pub), Pub: line,
		PEM: string(pem.EncodeToMemory(blk)), Created: time.Now().UnixMilli()}, nil
}

// NewEd25519 makes a new ED25519 key.
func NewEd25519(name, comment string) (SSHKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return SSHKey{}, err
	}
	return keyOf(name, priv, comment)
}

// ParseKey reads a private key file's contents. A key with a passphrase needs it (ErrNeedPassphrase).
func ParseKey(name string, data []byte, passphrase string) (SSHKey, error) {
	var raw any
	var err error
	if passphrase == "" {
		raw, err = ssh.ParseRawPrivateKey(data)
	} else {
		raw, err = ssh.ParseRawPrivateKeyWithPassphrase(data, []byte(passphrase))
	}
	var pm *ssh.PassphraseMissingError
	switch {
	case errors.As(err, &pm):
		return SSHKey{}, ErrNeedPassphrase
	case err != nil && strings.Contains(err.Error(), "decryption password incorrect"):
		return SSHKey{}, errors.New("That passphrase doesn't open the key.")
	case err != nil:
		return SSHKey{}, fmt.Errorf("This isn't a private key SRT Studio can read (%v). Choose the key, not the .pub file.", err)
	}
	if k, ok := raw.(*ed25519.PrivateKey); ok {
		raw = *k
	}
	return keyOf(name, raw, "")
}

// Keys lists the keys in the vault.
func (b *Book) Keys() ([]vault.Item[SSHKey], error) { return vault.List[SSHKey](b.V, KindKey) }

// SaveKey adds a key (id "") or renames one. Names are unique.
func (b *Book) SaveKey(id string, k SSHKey) (string, error) {
	k.Name = strings.TrimSpace(k.Name)
	if k.Name == "" || len(k.Name) > 64 {
		return "", &FieldError{"name", "Give the key a name of 1 to 64 characters."}
	}
	all, err := b.Keys()
	if err != nil {
		return "", err
	}
	for _, it := range all {
		if it.ID != id && strings.EqualFold(it.Value.Name, k.Name) {
			return "", &FieldError{"name", "A key with that name is already in the vault."}
		}
		if it.ID != id && it.Value.FP == k.FP {
			return "", &FieldError{"key", "This key is in the vault already, as " + it.Value.Name + "."}
		}
	}
	if id == "" {
		id = vault.NewID()
	}
	return b.V.Put(KindKey, id, k)
}

// KeyUsers lists the servers that log in with a vault key.
func (b *Book) KeyUsers(keyID string) ([]vault.Item[Server], error) {
	all, err := b.Servers()
	if err != nil {
		return nil, err
	}
	var out []vault.Item[Server]
	for _, it := range all {
		if it.Value.Auth == AuthKey && it.Value.KeyID == keyID {
			out = append(out, it)
		}
	}
	return out, nil
}

// RemoveKey deletes a vault key no server uses.
func (b *Book) RemoveKey(id string) error {
	users, err := b.KeyUsers(id)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		return fmt.Errorf("%s logs in with this key. Change its login first.", users[0].Value.Name)
	}
	return b.V.Delete(id)
}
