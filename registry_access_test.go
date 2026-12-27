package registry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRegistryAccessWireFormat(t *testing.T) {
	var got []string
	client := updatesClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("%s sent the client's own credential", r.URL.Path)
		}
		encoded, _ := json.Marshal(body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(encoded))
		switch r.URL.Path {
		case "/v1/auth/registry/authorize":
			_, _ = io.WriteString(w, `{"device_code":"d","user_code":"WDJB-MJHT","verification_uri":"https://x.test/device","expires_in":900,"interval":5}`)
		case "/v1/auth/registry/token":
			_, _ = io.WriteString(w, `{"access_token":"a","refresh_token":"r2","expires_in":900,"connection_expires_at":"2027-01-26T00:00:00Z"}`)
		}
	}, WithToken("session"))
	ctx := context.Background()

	started, err := client.AuthorizeRegistryAccess(ctx, "MacBook")
	if err != nil || started.UserCode != "WDJB-MJHT" || started.Interval != 5 {
		t.Fatalf("authorize = %+v, %v", started, err)
	}
	redeemed, err := client.RedeemRegistryAccess(ctx, "d")
	if err != nil || redeemed.AccessToken != "a" || redeemed.RefreshToken != "r2" || redeemed.ConnectionExpiresAt.IsZero() {
		t.Fatalf("redeem = %+v, %v", redeemed, err)
	}
	if _, err = client.RenewRegistryAccess(ctx, "r1"); err != nil {
		t.Fatal(err)
	}
	if err = client.RevokeRegistryAccess(ctx, "r2"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`POST /v1/auth/registry/authorize {"client_id":"omniview-desktop","device_name":"MacBook","scope":"shared:read"}`,
		`POST /v1/auth/registry/token {"client_id":"omniview-desktop","device_code":"d","grant_type":"urn:ietf:params:oauth:grant-type:device_code"}`,
		`POST /v1/auth/registry/token {"client_id":"omniview-desktop","grant_type":"refresh_token","refresh_token":"r1"}`,
		`POST /v1/auth/registry/revoke {"token":"r2"}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Only a 400 with a code is an answer about the token. Anything else must not look like a sign-out.
func TestRegistryAccessRefusals(t *testing.T) {
	for _, test := range []struct {
		body   string
		status int
		code   string
	}{
		{`{"error":"invalid_grant"}`, 400, AuthInvalidGrant},
		{`{"error":"slow_down"}`, 400, AuthSlowDown},
		{`{"error":"invalid_grant"}`, 502, ""},
		{`{"error":"temporarily_unavailable"}`, 503, ""},
		{`not found`, 404, ""},
		{`{"access_token":"secret-value"`, 200, ""},
		{`{"access_token":"secret-value"}`, 200, ""},
	} {
		client := updatesClient(t, answerUpdates(test.status, test.body))
		_, err := client.RenewRegistryAccess(context.Background(), "r")
		if err == nil {
			t.Fatalf("%d %s: no error", test.status, test.body)
		}
		if strings.Contains(err.Error(), "secret-value") {
			t.Errorf("the error quotes a token: %v", err)
		}
		var refusal *DeviceAuthError
		code := ""
		if errors.As(err, &refusal) {
			code = refusal.Code
		}
		if code != test.code {
			t.Errorf("%d %s: code = %q, want %q", test.status, test.body, code, test.code)
		}
	}
}

func TestSharedPluginFields(t *testing.T) {
	client := updatesClient(t, answerUpdates(200, `{"success":true,"sign_in_required":true,"data":[
		{"id":"aws","group_names":["Design partners"],"offered_until":"2027-03-12T00:00:00Z",
		 "version":{"version":"0.4.5","test_notes":"Try SSO"}},
		{"id":"gcp","group_names":[],"offered_until":null,"unavailable":"no_build"}]}`))
	list, err := client.ListPlugins(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !list.SignInRequired || len(list.Items) != 2 {
		t.Fatalf("list = %+v", list)
	}
	aws, gcp := list.Items[0], list.Items[1]
	if len(aws.GroupNames) != 1 || aws.OfferedUntil == nil || aws.Version.TestNotes != "Try SSO" || aws.Unavailable != "" {
		t.Errorf("aws = %+v", aws)
	}
	if gcp.Unavailable != UnavailableNoBuild || gcp.OfferedUntil != nil {
		t.Errorf("gcp = %+v", gcp)
	}
}

func TestCheckUpdatesOfSharedPlugins(t *testing.T) {
	client := updatesClient(t, answerUpdates(200, `{"success":true,"data":[
		{"id":"aws","status":"sign_in_required"},{"id":"gcp","status":"current","offer":"none","installed_withdrawn":true}]}`))
	got, err := client.CheckUpdates(context.Background(), "darwin_arm64", []InstalledPlugin{{ID: "aws"}, {ID: "gcp"}})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Status != UpdateSignInRequired || got[1].Offer != OfferNone || !got[1].InstalledWithdrawn {
		t.Fatalf("updates = %+v", got)
	}
}
