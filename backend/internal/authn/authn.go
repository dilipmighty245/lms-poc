// Package authn handles passwords and tokens. There is no default signing key:
// the service refuses to start without one.
package authn

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/argon2"
)

const (
	AccessTTL      = 15 * time.Minute
	RefreshTTL     = 7 * 24 * time.Hour
	MinPasswordLen = 12

	argonTime, argonMem, argonThreads, argonKeyLen = 3, 64 * 1024, 2, 32
)

var ErrBadPassword = errors.New("password does not meet policy")

// CheckPolicy enforces a minimum length (NIST-style: length over composition).
func CheckPolicy(pw string) error {
	if utf8.RuneCountInString(pw) < MinPasswordLen {
		return fmt.Errorf("%w: at least %d characters", ErrBadPassword, MinPasswordLen)
	}
	if len(pw) > 256 {
		return fmt.Errorf("%w: too long", ErrBadPassword)
	}
	return nil
}

// HashPassword returns an argon2id hash with a per-password random salt.
func HashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMem, argonThreads, argonKeyLen)
	return fmt.Sprintf("argon2id$%d$%d$%d$%s$%s", argonTime, argonMem, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword compares in constant time. A malformed hash never verifies.
func VerifyPassword(pw, encoded string) bool {
	p := strings.Split(encoded, "$")
	if len(p) != 6 || p[0] != "argon2id" {
		return false
	}
	var t, m uint32
	var th uint8
	if _, err := fmt.Sscanf(p[1]+" "+p[2]+" "+p[3], "%d %d %d", &t, &m, &th); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(p[4])
	want, err2 := base64.RawStdEncoding.DecodeString(p[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, th, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// DummyVerify burns comparable CPU when the account does not exist, so
// response time does not reveal which emails are registered.
func DummyVerify(pw string) {
	argon2.IDKey([]byte(pw), make([]byte, 16), argonTime, argonMem, argonThreads, argonKeyLen)
}

type Claims struct {
	Tenant string `json:"tenant"` // "_platform" for platform principals
	SID    string `json:"sid"`
	jwt.RegisteredClaims
}

type Signer struct {
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

// NewSigner builds a signer from a base64 32-byte Ed25519 seed. Empty is an error.
func NewSigner(seedB64 string) (*Signer, error) {
	if seedB64 == "" {
		return nil, errors.New("LMS_SIGNING_KEY is not set; refusing to start without a signing key")
	}
	seed, err := base64.StdEncoding.DecodeString(seedB64)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("LMS_SIGNING_KEY must be base64 of %d bytes", ed25519.SeedSize)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return &Signer{priv: priv, pub: priv.Public().(ed25519.PublicKey)}, nil
}

// GenerateSeed returns a fresh base64 seed suitable for LMS_SIGNING_KEY.
func GenerateSeed() string {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(seed)
}

func (s *Signer) Issue(sub, tenant, sid string, now time.Time) (string, time.Time, error) {
	exp := now.Add(AccessTTL)
	c := Claims{Tenant: tenant, SID: sid, RegisteredClaims: jwt.RegisteredClaims{
		Subject: sub, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(exp), Issuer: "lms"}}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, c).SignedString(s.priv)
	return tok, exp, err
}

func (s *Signer) Verify(token string) (*Claims, error) {
	var c Claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return s.pub, nil },
		jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer("lms"), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if c.Subject == "" || c.SID == "" || c.Tenant == "" {
		return nil, errors.New("incomplete claims")
	}
	return &c, nil
}

// NewRefreshToken returns an opaque token and its storage hash.
func NewRefreshToken() (token, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashRefresh(token)
}

func HashRefresh(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}
