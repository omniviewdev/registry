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
	for _, expected := range []string{OmniviewPublicKeyHex, marketplacePublicKeyHex} {
		if !slices.Contains(defaultKeys, expected) {
			t.Fatalf("embedded key absent from default trust: %q", expected)
		}
	}
	base := WithBaseURL(server.URL)
	optA := WithVerificationKey(keyA)
	clientA := NewClient(base, optA)
	clientB := NewClient(base, WithVerificationKey(keyB))
	copy(keyA, keyB)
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
