package registry

import (
	"encoding/json"
	"time"
)

// Plugin represents a plugin in the registry.
type Plugin struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	IconURL       string         `json:"icon_url"`
	Category      string         `json:"category"`
	Tags          []string       `json:"tags"`
	License       string         `json:"license"`
	Repository    string         `json:"repository"`
	URL           string         `json:"url"`
	Readme        string         `json:"readme"`
	Official      bool           `json:"official"`
	Featured      bool           `json:"featured"`
	DownloadCount int64          `json:"download_count"`
	AverageRating float64        `json:"average_rating"`
	ReviewCount   int64          `json:"review_count"`
	PublisherID   string         `json:"publisher_id"`
	PublisherName string         `json:"publisher_name"`
	LatestVersion string         `json:"latest_version"`
	Version       *PluginVersion `json:"version,omitempty"`
	Author        PluginAuthor   `json:"author"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`

	// LatestReleaseAt is the publication time of LatestVersion in a catalog summary, when known.
	LatestReleaseAt *time.Time `json:"latest_release_at"`

	// The fields below are set only by the registry of plugins shared with a person.

	// GroupNames are the person's tester groups. A member of the publisher has access without one.
	GroupNames []string `json:"group_names,omitempty"`
	// OfferedUntil is when testers stop being offered the latest build. Nil for a member of the publisher.
	OfferedUntil *time.Time `json:"offered_until,omitempty"`
	// Unavailable says why there is no latest build for this person.
	Unavailable UnavailableReason `json:"unavailable,omitempty"`
}

// UnavailableReason says why a shared plugin has no build that a person can use. A newer registry may send values that
// have no constant here.
type UnavailableReason string

const (
	// UnavailableNoBuild means that no build is offered to the person, or all of them are too old.
	UnavailableNoBuild UnavailableReason = "no_build"
	// UnavailableHostTooOld means that the newest build needs a newer Omniview.
	UnavailableHostTooOld UnavailableReason = "omniview_too_old"
	// UnavailableIncompatible means that no build runs on this Omniview, for another reason.
	UnavailableIncompatible UnavailableReason = "incompatible"
)

// PluginAuthor identifies the author of a plugin.
type PluginAuthor struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	URL   string `json:"url"`
}

// PluginVersion represents a specific version of a plugin.
type PluginVersion struct {
	ID            string              `json:"id"`
	PluginID      string              `json:"plugin_id"`
	Version       string              `json:"version"`
	Channel       string              `json:"channel"`
	Description   string              `json:"description"`
	Changelog     string              `json:"changelog"`
	MinIDEVersion string              `json:"min_ide_version"`
	MaxIDEVersion string              `json:"max_ide_version"`
	Capabilities  []string            `json:"capabilities"` // Declaration IDs, not grants. Nil means unrecorded; [] means none.
	Visible       bool                `json:"visible"`
	Artifacts     map[string]Artifact `json:"artifacts,omitempty"`
	CreatedAt     time.Time           `json:"created_at"`
	UpdatedAt     time.Time           `json:"updated_at"`

	// PublishedAt is the recorded publication time, if known.
	PublishedAt *time.Time `json:"published_at"`
	// TestNotes says what testers of a shared build should try.
	TestNotes string `json:"test_notes,omitempty"`
	// Release is the release as data (schema omniview.release/v1), as the publisher sent it. Nil means none. It comes
	// with the changelog, so ListOptions.Summary leaves it out.
	Release json.RawMessage `json:"release,omitempty"`
}

// Artifact represents a platform-specific build artifact.
type Artifact struct {
	Checksum    string `json:"checksum"`     // SHA-256 hex
	Signature   string `json:"signature"`    // base64 Ed25519
	DownloadURL string `json:"download_url"` // relative CDN path
	Size        int64  `json:"size"`
}

// Review represents a user review of a plugin.
type Review struct {
	ID         string     `json:"id"`
	PluginID   string     `json:"plugin_id"`
	UserID     uint       `json:"user_id"`
	Rating     int        `json:"rating"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	Response   string     `json:"response,omitempty"`
	ResponseAt *time.Time `json:"response_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// CreateReviewInput is the request body for creating a review.
type CreateReviewInput struct {
	Rating int    `json:"rating"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

// Publisher represents a plugin publisher organization.
type Publisher struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	Website     string    `json:"website"`
	Logo        string    `json:"logo"`
	Verified    bool      `json:"verified"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// PublisherAccess describes the caller's permissions for a publisher.
type PublisherAccess struct {
	PublisherID      string `json:"publisher_id"`
	Slug             string `json:"slug"`
	Member           bool   `json:"member"`
	Role             string `json:"role"`
	CanPublish       bool   `json:"can_publish"`
	CanManagePlugins bool   `json:"can_manage_plugins"`
	CanManageMembers bool   `json:"can_manage_members"`
}

// DownloadStats holds aggregate download statistics for a plugin.
type DownloadStats struct {
	PluginID   string             `json:"plugin_id"`
	TotalCount int64              `json:"total_count"`
	ByVersion  []VersionDownloads `json:"by_version,omitempty"`
}

// VersionDownloads holds per-version download counts.
type VersionDownloads struct {
	Version string `json:"version"`
	Count   int64  `json:"count"`
}

// DailyDownloads holds a single day's download count.
type DailyDownloads struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

// CategoryCount holds a category and its plugin count.
type CategoryCount struct {
	Category string `json:"category"`
	Count    int64  `json:"count"`
}
