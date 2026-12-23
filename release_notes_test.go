package registry

import "testing"

// The cases of the marketplace server's tests of the same rule.
func TestCheckReleaseNotes(t *testing.T) {
	const (
		ok       = ReleaseNotesReason("")
		empty    = ReleaseNotesEmpty
		headings = ReleaseNotesHeadingsOnly
		comments = ReleaseNotesCommentsOnly
		noText   = ReleaseNotesNoText
	)
	for _, tc := range []struct {
		version, channel, changelog string
		want                        ReleaseNotesReason
	}{
		{"1.0.0", "", "", empty},
		{"1.0.1", "", " \n\t\r\n ", empty},
		{"1.0.2", "", "# Kubernetes 1.2.3\n\n## Fixed\n###\n", headings},
		{"1.0.3", "", "Kubernetes 1.2.3\n===\nFixed\n---\n", headings},
		{"1.0.4", "", "# 1.0.4\n<!-- describe\nthe change -->\n", headings},
		{"1.0.13", "", "<!-- what changed? -->\n\n<!-- and why -->\n", comments},
		{"1.0.5", "", "***\n- \n* * *\n", noText},
		{"1.0.6", "", "# 1.0.6\n\nFix pod log streaming.", ok},
		{"1.0.7", "", "- Fix a crash\n---\n", ok},
		{"1.0.8", "", "https://example.com/changes", ok},
		{"1.0.9", "", "\ufeff# 1.0.9\n", headings},
		{"1.0.10", "", "<!-- todo\nFix a crash", comments},
		{"1.0.11", "", "Kubernetes 1.0.11\r\n===\r\n", headings},
		{"1.0.12", "", "ログの不具合を修正", ok},
		{"1.1.0-rc.1", "", "", ok},
		// A newer toolchain may know these unassigned characters as letters.
		{"1.0.0", "", "\u0378", ok},
		{"1.0.0", "", "\U00050000", ok},
		// Marks, punctuation, symbols, spaces, controls, format and private use.
		{"1.0.0", "", "\u0301 ! + \u00a0x\u0000", ok},
		{"1.0.0", "", "\u0301 ! + \U0001F680 \u00a0 \u0007 \u200b \ue000", noText},
		{"1.2.0-feature-xy.1.1", "feature-xy", "", ok},
		{"1.2.0", "feature-xy", "", ok},

		// What the server's semver parser takes for stable or cannot read.
		{"1.2.3+build", "", "", empty},
		{"1.2.3+build-1", "", "", empty},
		{"1.2.3-", "", "", empty},
		{"1.2.3+", "", "", empty},
		{"1.2.3-rc.1+", "", "", ok},
		{"1.2.3-rc..1", "", "", ok},
		{"1.2.3-01", "", "", empty},
		{"1.2.3-0a", "", "", ok},
		{"01.2.3-rc", "", "", empty},
		{"1.2-rc", "", "", empty},
		{"1.2.-0", "", "", empty},
		{"v1.2.3-rc", "", "", empty},
		{"1.2.3-rc_1", "", "", empty},
		{"1.2.3-rc+a+b", "", "", empty},
		{"18446744073709551616.0.0-rc", "", "", empty},
	} {
		if got := CheckReleaseNotes(tc.version, tc.channel, tc.changelog); got != tc.want {
			t.Errorf("CheckReleaseNotes(%q, %q, %q) = %q, want %q", tc.version, tc.channel, tc.changelog, got, tc.want)
		}
	}
}

func TestReleaseNotesReasonText(t *testing.T) {
	for reason, want := range map[ReleaseNotesReason]string{
		ReleaseNotesEmpty:         "the changelog is empty or was not sent",
		ReleaseNotesHeadingsOnly:  "the changelog has only headings, with no text under them",
		ReleaseNotesCommentsOnly:  "the changelog has only HTML comments",
		ReleaseNotesNoText:        "the changelog has no letters or digits outside headings and comments",
		"":                        "",
		"added_by_a_newer_server": "the changelog was not accepted as release notes",
	} {
		if got := reason.Text(); got != want {
			t.Errorf("%q.Text() = %q, want %q", reason, got, want)
		}
	}
}
