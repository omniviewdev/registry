package registry

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func signatureFixtureKey(seed byte) (ed25519.PublicKey, ed25519.PrivateKey) {
	raw := [ed25519.SeedSize]byte{seed}
	private := ed25519.NewKeyFromSeed(raw[:])
	return private.Public().(ed25519.PublicKey), private
}

func fixtureSignature(private ed25519.PrivateKey, checksum string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(private, []byte(checksum)))
}

func TestClientVerifyArtifactSignature(t *testing.T) {
	primary, private := signatureFixtureKey(1)
	_, otherPrivate := signatureFixtureKey(2)
	client := NewClient(WithVerificationKey(primary))
	const checksum = "abc123"
	sig := fixtureSignature(private, checksum)
	for _, tc := range []struct {
		name, checksum, sig string
		want               error
	}{
		{"valid", checksum, sig, nil},
		{"unsigned", checksum, "", ErrUnsignedArtifact},
		{"wrong key", checksum, fixtureSignature(otherPrivate, checksum), ErrInvalidSignature},
		{"tampered checksum", "tampered", sig, ErrInvalidSignature},
		{"malformed base64", checksum, "not-valid-base64!!!", ErrInvalidSignature},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := client.VerifyArtifactSignature(tc.checksum, tc.sig); !errors.Is(err, tc.want) {
				t.Errorf("verification error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestEmbeddedVerificationKeys(t *testing.T) {
	primary, primaryPrivate := signatureFixtureKey(1)
	fallback, fallbackPrivate := signatureFixtureKey(2)
	fallbackHex := hex.EncodeToString(fallback)
	client := &Client{verificationKeys: embeddedVerificationKeys(hex.EncodeToString(primary), fallbackHex)}
	for _, private := range []ed25519.PrivateKey{primaryPrivate, fallbackPrivate} {
		const checksum = "abc123"
		if err := client.VerifyArtifactSignature(checksum, fixtureSignature(private, checksum)); err != nil {
			t.Fatalf("embedded signature rejected: %v", err)
		}
	}
}

// The public manifest for kubernetes 0.8.2 (darwin_arm64) carries this signature.
// Keeping only the checksum and signature lets trust tests run offline.
const (
	rotationChecksum  = "399006201508361d835e6dbb2624a93449dfe3390aa9ead98da10adcf9312972"
	rotationSignature = "XbgCG6DLCGA2sSnIXTOJQwLsYBmiRoQPVclE48UQEnEAj81yyVD8bsVWfaOSqZ/tXF1qHJvDDGNeksSXufHMCg=="
)

func TestMarketplaceRotationTrust(t *testing.T) {
	privatePrimary, _ := signatureFixtureKey(1)
	privateHex := hex.EncodeToString(privatePrimary)
	pin := WithVerificationKey(privatePrimary)
	rotationConfigured := func(key string) bool {
		return strings.EqualFold(strings.TrimSpace(key), marketplacePublicKeyHex)
	}
	var defaultErr error = ErrInvalidSignature
	if strings.EqualFold(strings.TrimSpace(OmniviewPublicKeyHex), stockPrimaryPublicKeyHex) ||
		rotationConfigured(OmniviewPublicKeyHex) ||
		slices.ContainsFunc(strings.Split(AdditionalPublicKeysHex, ","), rotationConfigured) {
		defaultErr = nil
	}
	for _, tc := range []struct {
		name   string
		client *Client
		want   error
	}{
		{"stock primary", &Client{verificationKeys: embeddedVerificationKeys(stockPrimaryPublicKeyHex, "")}, nil},
		{"private linker primary", &Client{verificationKeys: embeddedVerificationKeys(privateHex, "")}, ErrInvalidSignature},
		{"explicit linker fallback", &Client{verificationKeys: embeddedVerificationKeys(privateHex, marketplacePublicKeyHex)}, nil},
		{"custom pin", NewClient(pin), ErrInvalidSignature},
		{"default client", NewClient(), defaultErr},
		{"reset", NewClient(pin, WithVerificationKey(nil)), defaultErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.client.VerifyArtifactSignature(rotationChecksum, rotationSignature); !errors.Is(err, tc.want) {
				t.Fatalf("rotation signature verification = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestInvalidVerificationPinsFailClosed(t *testing.T) {
	identity := [ed25519.PublicKeySize]byte{1}
	for _, tc := range []struct {
		name string
		key  ed25519.PublicKey
	}{
		{"wrong length", []byte{1}},
		{"invalid encoding", bytes.Repeat([]byte{0xff}, ed25519.PublicKeySize)},
		{"identity", identity[:]},
		{"other low order", make([]byte, ed25519.PublicKeySize)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient(WithVerificationKey(tc.key))
			if keys := client.TrustedPublicKeys(); len(keys) != 0 {
				t.Fatalf("invalid custom pin left keys trusted: %v", keys)
			}
			if err := client.VerifyArtifactSignature(rotationChecksum, rotationSignature); !errors.Is(err, ErrInvalidSignature) {
				t.Fatalf("invalid custom pin did not reject signature: %v", err)
			}
			encoded := hex.EncodeToString(tc.key)
			rejectEmbedded := func(t *testing.T, primary, additional string) {
				t.Helper()
				defer func() {
					if recover() == nil {
						t.Error("invalid linker pin was accepted")
					}
				}()
				embeddedVerificationKeys(primary, additional)
			}
			t.Run("linker primary", func(t *testing.T) { rejectEmbedded(t, encoded, "") })
			t.Run("linker fallback", func(t *testing.T) {
				rejectEmbedded(t, stockPrimaryPublicKeyHex, encoded)
			})
		})
	}
}

func TestDownloadPluginUsesClientTrust(t *testing.T) {
	keyA, privateA := signatureFixtureKey(1)
	keyB, privateB := signatureFixtureKey(2)
	data := []byte("test artifact")
	hash := sha256.Sum256(data)
	checksum := hex.EncodeToString(hash[:])
	signatures := map[string]string{"1.0.0": fixtureSignature(privateA, checksum), "2.0.0": fixtureSignature(privateB, checksum)}
	platform := CurrentPlatform()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/plugins/test-plugin/versions/{version}", func(w http.ResponseWriter, r *http.Request) {
		artifact := Artifact{Checksum: checksum, Signature: signatures[r.PathValue("version")], Size: int64(len(data))}
		writeJSON(w, map[string]any{"success": true, "data": PluginVersion{Artifacts: map[string]Artifact{platform: artifact}}})
	})
	mux.HandleFunc("GET /v1/plugins/test-plugin/download/{version}/{arch}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+r.Host+"/artifact", http.StatusFound)
	})
	mux.HandleFunc("GET /artifact", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "artifact", time.Time{}, bytes.NewReader(data))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	defaultKeys := NewClient().TrustedPublicKeys()
	primary := mustDecodePublicKey(OmniviewPublicKeyHex)
	if len(defaultKeys) == 0 || defaultKeys[0] != hex.EncodeToString(primary[:]) {
		t.Fatalf("compiled primary absent from default trust: %v", defaultKeys)
	}
	base := WithBaseURL(server.URL)
	optA := WithVerificationKey(keyA)
	clientA := NewClient(base, optA)
	clientB := NewClient(base, WithVerificationKey(keyB))
	copy(keyA, keyB)
	savedOption := NewClient(base, optA)
	reset := NewClient(base, optA, WithVerificationKey(nil))
	omitted := NewClient(base)
	for _, client := range []*Client{reset, omitted} {
		if got := client.TrustedPublicKeys(); !slices.Equal(got, defaultKeys) {
			t.Fatalf("after custom clients, default trust = %v, want %v", got, defaultKeys)
		}
	}
	invalid := NewClient(base, WithVerificationKey(keyB[:1]))
	if got := invalid.TrustedPublicKeys(); len(got) != 0 {
		t.Fatalf("malformed custom key must not fall back to %v", got)
	}

	for _, tc := range []struct {
		name   string
		client *Client
		accept string
		reject []string
	}{
		{"client A", clientA, "1.0.0", []string{"2.0.0"}},
		{"saved option after input mutation", savedOption, "1.0.0", []string{"2.0.0"}},
		{"client B", clientB, "2.0.0", []string{"1.0.0"}},
		{"reset", reset, "", []string{"1.0.0", "2.0.0"}},
		{"omitted", omitted, "", []string{"1.0.0", "2.0.0"}},
		{"malformed", invalid, "", []string{"1.0.0", "2.0.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			download := func(version string) (string, error) {
				path, err := tc.client.DownloadPlugin(context.Background(), "test-plugin", version)
				if path != "" {
					t.Cleanup(func() { _ = os.Remove(path) })
				}
				return path, err
			}
			if tc.accept != "" {
				path, err := download(tc.accept)
				if err != nil {
					t.Fatal(err)
				}
				if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
					t.Fatalf("verified download = %q, %v", got, err)
				}
			}
			for _, version := range tc.reject {
				if path, err := download(version); path != "" || !errors.Is(err, ErrInvalidSignature) {
					t.Errorf("download %s = %q, %v; want signature rejection", version, path, err)
				}
			}
		})
	}
}
