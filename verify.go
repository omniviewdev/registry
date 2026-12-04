package registry

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"filippo.io/edwards25519"
)

// OmniviewPublicKeyHex is the hex-encoded primary Ed25519 public key.
// It can be overridden at build time with -ldflags -X.
var OmniviewPublicKeyHex = stockPrimaryPublicKeyHex

// AdditionalPublicKeysHex is a comma-separated list of Ed25519 public keys
// to trust by default. It can be set at build time with -ldflags -X.
var AdditionalPublicKeysHex = ""

const stockPrimaryPublicKeyHex = "c84100654c6c0d42e8a86f16253a21b7f01b8e914d83ba07ce072f086a8add31"

// Only the stock primary implicitly trusts the marketplace rotation key.
const marketplacePublicKeyHex = "d3cbf3ecdddc060ad36f85f9621bb69c0b46f6dffedfba0bc0c09f6b5618c40e"

type verificationKey [ed25519.PublicKeySize]byte

// Decode linker values once, before any clients can be constructed. Neither
// later configuration nor mutation of the exported linker values changes them.
var defaultVerificationKeys = embeddedVerificationKeys(OmniviewPublicKeyHex, AdditionalPublicKeysHex)

func embeddedVerificationKeys(primary, additional string) []verificationKey {
	keys := []verificationKey{mustDecodePublicKey(primary)}
	if strings.EqualFold(strings.TrimSpace(primary), stockPrimaryPublicKeyHex) {
		keys = append(keys, mustDecodePublicKey(marketplacePublicKeyHex))
	}
	for _, raw := range strings.Split(additional, ",") {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		key := mustDecodePublicKey(raw)
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func mustDecodePublicKey(hexKey string) verificationKey {
	key, err := hex.DecodeString(strings.TrimSpace(hexKey))
	if err != nil {
		panic(fmt.Sprintf("failed to decode embedded public key: %v", err))
	}
	decoded, err := validatePublicKey(key)
	if err != nil {
		panic(fmt.Sprintf("invalid embedded public key: %v", err))
	}
	return decoded
}

func validatePublicKey(key []byte) (verificationKey, error) {
	if len(key) != ed25519.PublicKeySize {
		return verificationKey{}, fmt.Errorf("invalid public key length: got %d bytes, want %d", len(key), ed25519.PublicKeySize)
	}
	snapshot := verificationKey(key)
	point, err := new(edwards25519.Point).SetBytes(snapshot[:])
	if err != nil || !bytes.Equal(point.Bytes(), snapshot[:]) {
		return verificationKey{}, errors.New("invalid Ed25519 public key encoding")
	}
	if new(edwards25519.Point).MultByCofactor(point).Equal(edwards25519.NewIdentityPoint()) == 1 {
		return verificationKey{}, errors.New("low-order Ed25519 public key")
	}
	return snapshot, nil
}

// WithVerificationKey pins the client to a copy of key instead of the embedded keys.
// An empty key uses the embedded keys. A nonempty invalid key trusts no keys.
func WithVerificationKey(key ed25519.PublicKey) Option {
	var keys []verificationKey
	if len(key) == 0 {
		keys = defaultVerificationKeys
	} else if decoded, err := validatePublicKey(key); err == nil {
		keys = []verificationKey{decoded}
	}
	return Option{func(c *Client) { c.verificationKeys = keys }}
}

// TrustedPublicKeys returns copies of the hex-encoded keys trusted by this client.
func (c *Client) TrustedPublicKeys() []string {
	keys := make([]string, len(c.verificationKeys))
	for i := range c.verificationKeys {
		keys[i] = hex.EncodeToString(c.verificationKeys[i][:])
	}
	return keys
}

// VerifyArtifactSignature verifies that a key trusted by this client signed the checksum.
func (c *Client) VerifyArtifactSignature(checksum, signatureB64 string) error {
	if signatureB64 == "" {
		return ErrUnsignedArtifact
	}

	sig, err := base64.StdEncoding.DecodeString(signatureB64)
	if err != nil {
		return fmt.Errorf("%w: malformed base64: %v", ErrInvalidSignature, err)
	}

	message := []byte(checksum)
	for i := range c.verificationKeys {
		if ed25519.Verify(c.verificationKeys[i][:], message, sig) {
			return nil
		}
	}
	return ErrInvalidSignature
}
