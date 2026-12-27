package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	registryAccessClient = "omniview-desktop"
	registryAccessScope  = "shared:read"

	// maxRegistryAccessResponse bounds an answer of the sign-in, which is a few hundred bytes.
	maxRegistryAccessResponse = 64 << 10
)

// The codes of a DeviceAuthError that a sign-in or a renewal of registry access answers.
const (
	// AuthPending means that the person has not answered yet.
	AuthPending = "authorization_pending"
	// AuthSlowDown means: keep the token and ask again later.
	AuthSlowDown = "slow_down"
	// AuthExpired means that the person did not answer in time.
	AuthExpired = "expired_token"
	// AuthDenied means that the person refused.
	AuthDenied = "access_denied"
	// AuthInvalidGrant is the only answer to a renewal that means signed out.
	AuthInvalidGrant = "invalid_grant"
)

// RegistryAccess lets an app read the plugins shared with a person.
type RegistryAccess struct {
	AccessToken string `json:"access_token"`
	// RefreshToken replaces the one that was sent. Save it before AccessToken is used: that retires the old one.
	RefreshToken string `json:"refresh_token"`
	// ExpiresIn is the life of AccessToken in seconds.
	ExpiresIn int `json:"expires_in"`
	// ConnectionExpiresAt is when the person has to sign in again.
	ConnectionExpiresAt time.Time `json:"connection_expires_at"`
}

// AuthorizeRegistryAccess starts the sign-in that lets this app read the plugins shared with a person. The person
// approves it in a browser, where deviceName tells their computers apart.
func (c *Client) AuthorizeRegistryAccess(ctx context.Context, deviceName string) (*DeviceAuthInitiateResponse, error) {
	var out DeviceAuthInitiateResponse
	err := c.postRegistryAccess(ctx, "authorize", map[string]string{
		"client_id": registryAccessClient, "scope": registryAccessScope, "device_name": deviceName,
	}, &out)
	if err != nil {
		return nil, err
	}
	if out.DeviceCode == "" || out.UserCode == "" || out.VerificationURI == "" {
		return nil, fmt.Errorf("registry answered an incomplete sign-in")
	}
	return &out, nil
}

// RedeemRegistryAccess asks whether the person has approved the sign-in. Until then it returns a *DeviceAuthError.
func (c *Client) RedeemRegistryAccess(ctx context.Context, deviceCode string) (*RegistryAccess, error) {
	return c.registryAccess(ctx, map[string]string{
		"client_id": registryAccessClient, "device_code": deviceCode,
		"grant_type": "urn:ietf:params:oauth:grant-type:device_code",
	})
}

// RenewRegistryAccess gets new tokens. Only a *DeviceAuthError with AuthInvalidGrant means that the person is signed
// out. After any other error the refresh token is kept and tried again later.
func (c *Client) RenewRegistryAccess(ctx context.Context, refreshToken string) (*RegistryAccess, error) {
	return c.registryAccess(ctx, map[string]string{
		"client_id": registryAccessClient, "refresh_token": refreshToken, "grant_type": "refresh_token",
	})
}

// RevokeRegistryAccess ends the connection that a token belongs to. An unknown token is no error.
func (c *Client) RevokeRegistryAccess(ctx context.Context, token string) error {
	return c.postRegistryAccess(ctx, "revoke", map[string]string{"token": token}, nil)
}

func (c *Client) registryAccess(ctx context.Context, body map[string]string) (*RegistryAccess, error) {
	var out RegistryAccess
	if err := c.postRegistryAccess(ctx, "token", body, &out); err != nil {
		return nil, err
	}
	if out.AccessToken == "" || out.RefreshToken == "" || out.ExpiresIn <= 0 {
		return nil, fmt.Errorf("registry answered incomplete tokens")
	}
	return &out, nil
}

// postRegistryAccess sends no credential of the client: the body holds what the request needs. The answers have no
// envelope, as RFC 6749 wants them.
func (c *Client) postRegistryAccess(ctx context.Context, action string, body map[string]string, dst any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshaling request body: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/auth/registry/"+action, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("executing request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxRegistryAccessResponse))
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}
	if resp.StatusCode == http.StatusBadRequest {
		var refusal DeviceAuthError
		if json.Unmarshal(answer, &refusal) == nil && refusal.Code != "" {
			return &refusal
		}
	}
	if resp.StatusCode != http.StatusOK {
		return newAPIError(resp.StatusCode, answer)
	}
	if dst == nil {
		return nil
	}
	if err = json.Unmarshal(answer, dst); err != nil {
		// The error of the decoder can quote the answer, which holds tokens.
		return fmt.Errorf("registry answered a sign-in that cannot be read")
	}
	return nil
}
