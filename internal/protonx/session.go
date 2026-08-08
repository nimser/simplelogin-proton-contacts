// Package protonx wraps go-proton-api with the session handling and contact
// card shape this tool needs.
//
// Two secrets are kept between runs. The refresh token authenticates without a
// second factor; the mailbox password unlocks the contact keys, which are
// end-to-end encrypted and therefore unreadable to the server. Both live in an
// AES-256-GCM file whose key comes from a passphrase supplied at start.
package protonx

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ProtonMail/gluon/async"
	proton "github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"golang.org/x/crypto/scrypt"
)

const appVersion = "Other"

// ErrNoSession means nothing usable is stored yet: run the login command.
var ErrNoSession = errors.New("proton: no stored session")

// ErrDeauthenticated means the refresh token was rejected. Unattended runs
// cannot recover from this; a human has to log in again.
var ErrDeauthenticated = errors.New("proton: session revoked, log in again")

type session struct {
	Username        string `json:"username"`
	UID             string `json:"uid"`
	RefreshToken    string `json:"refresh_token"`
	MailboxPassword string `json:"mailbox_password"`
}

type Client struct {
	API     *proton.Client
	Keyring *crypto.KeyRing

	path   string
	secret []byte
	sess   session
}

func (c *Client) Close() {
	if c.API != nil {
		c.API.Close()
	}
	if c.Keyring != nil {
		c.Keyring.ClearPrivateParams()
	}
}

// Login performs the one interactive step of the whole system: SRP with the
// account password and, when enabled, a TOTP code. Everything after this runs
// unattended off the refresh token.
func Login(ctx context.Context, path string, secret []byte, username, password, mailboxPassword, totp string) error {
	m := proton.New(proton.WithAppVersion(appVersion))
	defer m.Close()

	api, auth, err := m.NewClientWithLogin(ctx, username, []byte(password))
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	defer api.Close()

	if auth.TwoFA.Enabled&proton.HasTOTP != 0 {
		if totp == "" {
			return errors.New("proton: account has TOTP enabled, a code is required")
		}
		if err := api.Auth2FA(ctx, proton.Auth2FAReq{TwoFactorCode: totp}); err != nil {
			return fmt.Errorf("2fa: %w", err)
		}
	}

	// One-password accounts unlock the keys with the login password itself.
	if mailboxPassword == "" {
		mailboxPassword = password
	}
	if auth.PasswordMode == proton.TwoPasswordMode && mailboxPassword == password {
		return errors.New("proton: account uses two-password mode, a mailbox password is required")
	}

	s := session{
		Username:        username,
		UID:             auth.UID,
		RefreshToken:    auth.RefreshToken,
		MailboxPassword: mailboxPassword,
	}

	// Fail before persisting if the stored mailbox password cannot unlock keys.
	if _, err := unlock(ctx, api, mailboxPassword); err != nil {
		return err
	}
	return save(path, secret, s)
}

// Connect restores the stored session and unlocks the user keyring.
func Connect(ctx context.Context, path string, secret []byte) (*Client, error) {
	s, err := load(path, secret)
	if err != nil {
		return nil, err
	}

	m := proton.New(proton.WithAppVersion(appVersion))

	api, auth, err := m.NewClientWithRefresh(ctx, s.UID, s.RefreshToken)
	if err != nil {
		m.Close()
		return nil, fmt.Errorf("%w: %v", ErrDeauthenticated, err)
	}

	c := &Client{API: api, path: path, secret: secret, sess: s}

	c.sess.UID = auth.UID
	c.sess.RefreshToken = auth.RefreshToken
	if err := save(path, secret, c.sess); err != nil {
		c.Close()
		return nil, err
	}

	// Refresh tokens rotate on every use; a missed write locks the next run out.
	api.AddAuthHandler(func(auth proton.Auth) {
		c.sess.UID = auth.UID
		c.sess.RefreshToken = auth.RefreshToken
		_ = save(path, secret, c.sess)
	})

	kr, err := unlock(ctx, api, s.MailboxPassword)
	if err != nil {
		c.Close()
		return nil, err
	}
	c.Keyring = kr

	return c, nil
}

func unlock(ctx context.Context, api *proton.Client, mailboxPassword string) (*crypto.KeyRing, error) {
	user, err := api.GetUser(ctx)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	addrs, err := api.GetAddresses(ctx)
	if err != nil {
		return nil, fmt.Errorf("get addresses: %w", err)
	}
	salts, err := api.GetSalts(ctx)
	if err != nil {
		return nil, fmt.Errorf("get salts: %w", err)
	}
	saltedPass, err := salts.SaltForKey([]byte(mailboxPassword), user.Keys.Primary().ID)
	if err != nil {
		return nil, fmt.Errorf("salt key: %w", err)
	}
	userKR, _, err := proton.Unlock(user, addrs, saltedPass, async.NoopPanicHandler{})
	if err != nil {
		return nil, fmt.Errorf("unlock keyring: %w", err)
	}
	return userKR, nil
}

type envelope struct {
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

func save(path string, secret []byte, s session) error {
	plain, err := json.Marshal(s)
	if err != nil {
		return err
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	gcm, err := aead(secret, salt)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}

	blob, err := json.Marshal(envelope{
		Salt:       salt,
		Nonce:      nonce,
		Ciphertext: gcm.Seal(nil, nonce, plain, nil),
	})
	if err != nil {
		return err
	}

	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}

	// Rename in, so a crash mid-write cannot leave an unreadable session.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, blob, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func load(path string, secret []byte) (session, error) {
	blob, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return session{}, ErrNoSession
	}
	if err != nil {
		return session{}, err
	}

	var env envelope
	if err := json.Unmarshal(blob, &env); err != nil {
		return session{}, fmt.Errorf("session file is corrupt: %w", err)
	}
	gcm, err := aead(secret, env.Salt)
	if err != nil {
		return session{}, err
	}
	plain, err := gcm.Open(nil, env.Nonce, env.Ciphertext, nil)
	if err != nil {
		return session{}, errors.New("proton: wrong secret or corrupt session file")
	}

	var s session
	if err := json.Unmarshal(plain, &s); err != nil {
		return session{}, err
	}
	return s, nil
}

func aead(secret, salt []byte) (cipher.AEAD, error) {
	key, err := scrypt.Key(secret, salt, 1<<15, 8, 1, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
