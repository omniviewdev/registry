package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// updatesClient serves every request with handler.
func updatesClient(t *testing.T, handler http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient(append([]Option{WithBaseURL(server.URL)}, opts...)...)
}

func answerUpdates(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestCheckUpdatesWireFormat(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	client := updatesClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/plugins/updates" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		const want = `{"platform":"darwin_arm64","plugins":[` +
			`{"id":"kubernetes","version":"0.8.2","channel":"feature-ui-next","pinned":true},` +
			`{"id":"gone","version":"1.0.0","channel":"","pinned":false}]}`
		if string(body) != want {
			t.Errorf("body = %s, want %s", body, want)
		}
		_, _ = io.WriteString(w, `{"success":true,"data":[{
			"id":"kubernetes","status":"update","channel_active":true,"installed_withdrawn":true,
			"target":{"version":"0.21.3","channel":"feature-ui-next","min_ide_version":"0.36.0","max_ide_version":"0.40.0","published_at":"2026-01-02T03:04:05Z","checksum":"`+sum+`","size":25593132},
			"blocked":{"version":"0.22.0","channel":"","reason":"from_the_future","min_ide_version":"0.37.0","max_ide_version":"0.41.0"}
		},{"id":"gone","status":"not_found","channel_active":false,"installed_withdrawn":false}]}`)
	}, WithToken("secret"))

	got, err := client.CheckUpdates(context.Background(), "darwin_arm64", []InstalledPlugin{
		{ID: "kubernetes", Version: "0.8.2", Channel: "feature-ui-next", Pinned: true},
		{ID: "gone", Version: "1.0.0"},
	})
	if err != nil {
		t.Fatal(err)
	}
	published := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	want := []PluginUpdate{{
		ID: "kubernetes", Status: UpdateAvailable, ChannelActive: true, InstalledWithdrawn: true,
		Target: &UpdateTarget{
			Version: "0.21.3", Channel: "feature-ui-next", MinIDEVersion: "0.36.0", MaxIDEVersion: "0.40.0",
			PublishedAt: &published, Checksum: sum, Size: 25593132,
		},
		Blocked: &BlockedUpdate{Version: "0.22.0", Reason: "from_the_future", MinIDEVersion: "0.37.0", MaxIDEVersion: "0.41.0"},
	}, {ID: "gone", Status: UpdateNotFound}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("updates = %+v, want %+v", got, want)
	}
}

func TestCheckUpdatesBatches(t *testing.T) {
	var sizes []int
	client := updatesClient(t, func(w http.ResponseWriter, r *http.Request) {
		var req updateCheckRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		sizes = append(sizes, len(req.Plugins))
		results := make([]PluginUpdate, len(req.Plugins))
		for i, p := range req.Plugins {
			results[i] = PluginUpdate{ID: p.ID, Status: UpdateCurrent}
		}
		writeJSON(w, map[string]any{"success": true, "data": results})
	})

	plugins := make([]InstalledPlugin, MaxUpdateCheckPlugins+1)
	for i := range plugins {
		plugins[i].ID = fmt.Sprintf("p%d", i)
	}
	got, err := client.CheckUpdates(context.Background(), "linux_amd64", plugins)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sizes, []int{200, 1}) {
		t.Fatalf("batch sizes = %v", sizes)
	}
	if len(got) != len(plugins) {
		t.Fatalf("got %d results", len(got))
	}
	for i := range got {
		if got[i].ID != plugins[i].ID {
			t.Fatalf("result %d = %q, want %q", i, got[i].ID, plugins[i].ID)
		}
	}
}

func TestCheckUpdatesEmpty(t *testing.T) {
	client := updatesClient(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected request")
	})
	got, err := client.CheckUpdates(context.Background(), "linux_amd64", nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("CheckUpdates = %v, %v", got, err)
	}
}

func TestCheckUpdatesRefusedStatus(t *testing.T) {
	for status, unsupported := range map[int]bool{
		http.StatusNotFound:            true,
		http.StatusMethodNotAllowed:    true,
		http.StatusNotImplemented:      true,
		http.StatusBadRequest:          false,
		http.StatusTooManyRequests:     false,
		http.StatusInternalServerError: false,
	} {
		client := updatesClient(t, answerUpdates(status, "refused"))
		_, err := client.CheckUpdates(context.Background(), "linux_amd64", []InstalledPlugin{{ID: "a"}})
		if got := errors.Is(err, ErrUpdateCheckUnsupported); got != unsupported {
			t.Errorf("status %d: unsupported = %v, err %v", status, got, err)
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != status {
			t.Errorf("status %d: err = %v, want APIError", status, err)
		}
	}
}

func TestCheckUpdatesRefusesBadAnswers(t *testing.T) {
	const a = `{"id":"a","status":"current"}`
	const b = `{"id":"b","status":"current"}`
	target := func(checksum string) string {
		return `{"id":"a","status":"update","target":{"version":"2.0.0","checksum":"` + checksum + `"}},` + b
	}
	for name, data := range map[string]string{
		"missing id":       a,
		"extra id":         a + "," + b + `,{"id":"c","status":"current"}`,
		"other id":         a + `,{"id":"c","status":"current"}`,
		"repeated id":      a + "," + a,
		"reordered ids":    b + "," + a,
		"no target":        `{"id":"a","status":"update"},` + b,
		"no checksum":      target(""),
		"short checksum":   target(strings.Repeat("a", 62)),
		"long checksum":    target(strings.Repeat("a", 66)),
		"non-hex checksum": target(strings.Repeat("g", 64)),
		"unknown status":   `{"id":"a","status":"later"},` + b,
		"oversized":        a + "," + b + strings.Repeat(" ", maxUpdateCheckResponse),
	} {
		t.Run(name, func(t *testing.T) {
			client := updatesClient(t, answerUpdates(http.StatusOK, `{"success":true,"data":[`+data+`]}`))
			got, err := client.CheckUpdates(context.Background(), "linux_amd64", []InstalledPlugin{{ID: "a"}, {ID: "b"}})
			if err == nil || got != nil {
				t.Fatalf("CheckUpdates = %+v, %v; want error", got, err)
			}
			if errors.Is(err, ErrUpdateCheckUnsupported) {
				t.Fatalf("bad answer reported as unsupported: %v", err)
			}
		})
	}
}
