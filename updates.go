package registry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// InstalledPlugin describes one installed plugin in an update check.
type InstalledPlugin struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	// Channel is "stable", "" (also stable) or "feature-<slug>".
	Channel string `json:"channel"`
	// Pinned keeps a feature channel from falling back to stable.
	Pinned bool `json:"pinned"`
}

// UpdateStatus is the outcome of an update check for one plugin.
type UpdateStatus string

const (
	// UpdateAvailable means the target is strictly newer than the installed version.
	UpdateAvailable UpdateStatus = "update"
	// UpdateCurrent means there is no newer release to install.
	UpdateCurrent UpdateStatus = "current"
	// UpdateNotFound means the plugin is missing or not public.
	UpdateNotFound UpdateStatus = "not_found"
	// UpdateSignInRequired is only for shared plugins: a member of the publisher has to sign in with GitHub again.
	UpdateSignInRequired UpdateStatus = "sign_in_required"
)

// UpdateOffer says what a person is offered of a shared plugin. UpdateCurrent alone does not tell being up to date from
// being offered nothing. It is empty for a public plugin, and a newer registry may send values that have no constant here.
type UpdateOffer string

const (
	OfferNewer      UpdateOffer = "newer"
	OfferCurrent    UpdateOffer = "current"
	OfferNone       UpdateOffer = "none"
	OfferHostTooOld UpdateOffer = "omniview_too_old"
)

// UpdateTarget is the release an update check offers.
type UpdateTarget struct {
	Version string `json:"version"`
	// Channel is "" for stable.
	Channel       string     `json:"channel"`
	MinIDEVersion string     `json:"min_ide_version"`
	MaxIDEVersion string     `json:"max_ide_version"`
	PublishedAt   *time.Time `json:"published_at"`
	Checksum      string     `json:"checksum"` // SHA-256 hex
	Size          int64      `json:"size"`
}

// BlockReason says why a newer release cannot be installed. A newer registry
// may send values that have no constant here.
type BlockReason string

const (
	BlockHostTooOld         BlockReason = "host_too_old"
	BlockHostTooNew         BlockReason = "host_too_new"
	BlockInvalidBounds      BlockReason = "invalid_bounds"
	BlockNoPlatformArtifact BlockReason = "no_platform_artifact"
)

// BlockedUpdate is the newest release that is newer than both the installed
// version and the target but cannot be installed.
type BlockedUpdate struct {
	Version string `json:"version"`
	// Channel is "" for stable.
	Channel       string      `json:"channel"`
	Reason        BlockReason `json:"reason"`
	MinIDEVersion string      `json:"min_ide_version"`
	MaxIDEVersion string      `json:"max_ide_version"`
}

// PluginUpdate is the update check result for one plugin.
type PluginUpdate struct {
	ID     string       `json:"id"`
	Status UpdateStatus `json:"status"`
	Offer  UpdateOffer  `json:"offer,omitempty"`
	// ChannelActive is false when the requested feature channel is not active.
	ChannelActive bool `json:"channel_active"`
	// InstalledWithdrawn means the installed version is hidden or deleted.
	InstalledWithdrawn bool `json:"installed_withdrawn"`
	// Target is set when Status is UpdateAvailable.
	Target  *UpdateTarget  `json:"target,omitempty"`
	Blocked *BlockedUpdate `json:"blocked,omitempty"`
}

// MaxUpdateCheckPlugins is the most plugins the registry accepts in one update
// check request.
const MaxUpdateCheckPlugins = 200

// maxUpdateCheckResponse bounds one answer. It allows about 20 KiB for each of
// MaxUpdateCheckPlugins results, far more than a result needs.
const maxUpdateCheckResponse = 4 << 20

// ErrUpdateCheckUnsupported means the registry is older than the update check
// endpoint: it answered 404, 405 or 501.
var ErrUpdateCheckUnsupported = errors.New("registry does not support update checks")

type updateCheckRequest struct {
	Platform string            `json:"platform"`
	Plugins  []InstalledPlugin `json:"plugins"`
}

// CheckUpdates asks which of the installed plugins have a release that the
// platform can install. Results are in the order of plugins, whose IDs must be
// unique. More than MaxUpdateCheckPlugins are sent in several requests, and any
// failed request fails the whole check.
//
// This is discovery only. The answer is not verified: installing a target still
// goes through GetVersion and DownloadPlugin, which check the artifact's
// checksum and signature.
func (c *Client) CheckUpdates(ctx context.Context, platform string, plugins []InstalledPlugin) ([]PluginUpdate, error) {
	updates := make([]PluginUpdate, 0, len(plugins))
	for batch := range slices.Chunk(plugins, MaxUpdateCheckPlugins) {
		results, err := c.checkUpdateBatch(ctx, platform, batch)
		if err != nil {
			return nil, fmt.Errorf("checking plugin updates: %w", err)
		}
		updates = append(updates, results...)
	}
	return updates, nil
}

func (c *Client) checkUpdateBatch(ctx context.Context, platform string, batch []InstalledPlugin) ([]PluginUpdate, error) {
	data, err := json.Marshal(updateCheckRequest{Platform: platform, Plugins: batch})
	if err != nil {
		return nil, fmt.Errorf("marshaling request body: %w", err)
	}
	var results []PluginUpdate
	err = c.doLimited(ctx, http.MethodPost, "/v1/plugins/updates", bytes.NewReader(data), &results, maxUpdateCheckResponse)
	if err != nil {
		// Unknown plugins are answered per item, so a 404 means the route is missing.
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			switch apiErr.StatusCode {
			case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
				return nil, fmt.Errorf("%w: %w", ErrUpdateCheckUnsupported, err)
			}
		}
		return nil, err
	}
	if len(results) != len(batch) {
		return nil, fmt.Errorf("registry answered %d plugins, asked about %d", len(results), len(batch))
	}
	for i := range results {
		r := &results[i]
		if r.ID != batch[i].ID {
			return nil, fmt.Errorf("registry answered plugin %q where %q was asked", r.ID, batch[i].ID)
		}
		switch r.Status {
		case UpdateCurrent, UpdateNotFound, UpdateSignInRequired:
		case UpdateAvailable:
			if r.Target == nil {
				return nil, fmt.Errorf("registry offered an update without a target for plugin %q", r.ID)
			}
		default:
			return nil, fmt.Errorf("registry answered unknown status %q for plugin %q", r.Status, r.ID)
		}
		if r.Target != nil {
			if sum, err := hex.DecodeString(r.Target.Checksum); err != nil || len(sum) != sha256.Size {
				return nil, fmt.Errorf("registry answered an invalid target checksum for plugin %q", r.ID)
			}
		}
	}
	return results, nil
}
