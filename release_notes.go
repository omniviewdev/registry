package registry

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// This rule must agree with api/internal/services/release_notes.go of the
// marketplace server, which is another module, keeps its own copy and has the
// last word. Change both together.

// MaxReleaseNotesLength is the longest changelog the marketplace takes, in
// characters (runes). It applies to every release.
const MaxReleaseNotesLength = 20_000

// ReleaseNotesExample shows release notes that say what changed.
const ReleaseNotesExample = "- Fix pod log streaming after a reconnect\n" +
	"- Add a namespace filter to the events view"

// ReleaseNotesReason says why a changelog does not count as release notes. Its
// values are those of APIError.Reason for code "release_notes_required".
type ReleaseNotesReason string

// Reasons a changelog does not count as release notes.
const (
	ReleaseNotesEmpty        ReleaseNotesReason = "empty"
	ReleaseNotesHeadingsOnly ReleaseNotesReason = "headings_only"
	ReleaseNotesCommentsOnly ReleaseNotesReason = "comments_only"
	ReleaseNotesNoText       ReleaseNotesReason = "no_text"
)

// Text describes the reason, to follow "because". It is "" for the zero value,
// which refuses nothing.
func (r ReleaseNotesReason) Text() string {
	switch r {
	case "":
		return ""
	case ReleaseNotesEmpty:
		return "the changelog is empty or was not sent"
	case ReleaseNotesHeadingsOnly:
		return "the changelog has only headings, with no text under them"
	case ReleaseNotesCommentsOnly:
		return "the changelog has only HTML comments"
	case ReleaseNotesNoText:
		return "the changelog has no letters or digits outside headings and comments"
	default:
		return "the changelog was not accepted as release notes"
	}
}

var (
	markdownComment         = regexp.MustCompile(`(?s)<!--.*?(?:-->|\z)`)
	markdownATXHeading      = regexp.MustCompile(`^ {0,3}#{1,6}(?:[ \t].*)?$`)
	markdownSetextUnderline = regexp.MustCompile(`^ {0,3}(?:=+|-+)[ \t]*$`)
	markdownListOrQuote     = regexp.MustCompile(`^ {0,3}(?:[-+*>]|\d+[.)])(?:[ \t]|$)`)
)

// CheckReleaseNotes returns why the marketplace would refuse the changelog of a
// release, or "" when it would not. A stable release, one without a prerelease
// suffix or a feature channel, needs text with letters or digits, other than
// Markdown headings and HTML comments. The length limit is separate.
func CheckReleaseNotes(version, channel, changelog string) ReleaseNotesReason {
	if channel != "" || isPrerelease(version) {
		return ""
	}
	changelog = strings.TrimPrefix(changelog, "\ufeff")
	visible := markdownComment.ReplaceAllString(changelog, "")
	if hasReleaseText(visible) {
		return ""
	}
	if strings.TrimSpace(changelog) == "" {
		return ReleaseNotesEmpty
	}
	rest := strings.TrimSpace(visible)
	if rest == "" {
		return ReleaseNotesCommentsOnly
	}
	previous := ""
	for rest != "" {
		var line string
		line, rest = cutLine(rest)
		if markdownATXHeading.MatchString(line) ||
			hasLetterOrDigit(previous) && markdownSetextUnderline.MatchString(line) {
			return ReleaseNotesHeadingsOnly
		}
		previous = line
	}
	return ReleaseNotesNoText
}

// isPrerelease reports whether version is strict semver with a non-empty
// prerelease, as the server's parser (Masterminds StrictNewVersion) reads it.
// "1.2.3-" and "1.2.3+" are therefore stable.
func isPrerelease(version string) bool {
	version, build, _ := strings.Cut(version, "+")
	core, pre, _ := strings.Cut(version, "-")
	numbers := strings.Split(core, ".")
	if pre == "" || len(numbers) != 3 {
		return false
	}
	for _, number := range numbers {
		if _, err := strconv.ParseUint(number, 10, 64); err != nil || leadingZero(number) {
			return false
		}
	}
	for more := true; more; {
		var id string
		id, pre, more = strings.Cut(pre, ".")
		if !isIdentifier(id) || leadingZero(id) && strings.Trim(id, "0123456789") == "" {
			return false
		}
	}
	for more := true; more; {
		var id string
		id, build, more = strings.Cut(build, ".")
		if !isIdentifier(id) {
			return false
		}
	}
	return true
}

func leadingZero(s string) bool { return len(s) > 1 && s[0] == '0' }

// isIdentifier reports whether s holds only ASCII letters, digits and hyphens.
// Like the server's parser, it takes an empty identifier.
func isIdentifier(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return r != '-' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	}) < 0
}

// cutLine returns the first line of s without its line ending, and the rest.
func cutLine(s string) (line, rest string) {
	line, rest, _ = strings.Cut(s, "\n")
	return strings.TrimRight(line, "\r"), rest
}

// hasLetterOrDigit also counts a character this toolchain does not know: its
// Unicode tables can be older than the server's, and the client must not refuse
// what the server accepts.
func hasLetterOrDigit(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r) ||
			!unicode.In(r, unicode.M, unicode.P, unicode.S, unicode.Z, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs)
	}) >= 0
}

// hasReleaseText reports whether a letter or digit remains outside headings. A
// lone link or image therefore counts.
func hasReleaseText(changelog string) bool {
	// pending holds whether the open paragraph has text. It stays undecided until
	// the next line shows that the paragraph is not a setext heading.
	pending := false
	for changelog != "" {
		var line string
		line, changelog = cutLine(changelog)
		text := hasLetterOrDigit(line)
		switch {
		case pending && markdownSetextUnderline.MatchString(line):
			pending = false
		case strings.TrimSpace(line) == "" || markdownATXHeading.MatchString(line):
			if pending {
				return true
			}
		case markdownListOrQuote.MatchString(line):
			// Never part of a setext heading.
			if pending || text {
				return true
			}
		default:
			pending = pending || text
		}
	}
	return pending
}
