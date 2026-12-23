package registry

import (
	"encoding/json"
	"errors"
	"fmt"
)

var (
	// ErrUnsignedArtifact is returned when an artifact has no signature.
	ErrUnsignedArtifact = errors.New("artifact is not signed")

	// ErrInvalidSignature is returned when an artifact signature fails verification.
	ErrInvalidSignature = errors.New("invalid artifact signature")

	// ErrNoPlatformArtifact is returned when no artifact exists for the current platform.
	ErrNoPlatformArtifact = errors.New("no artifact available for current platform")

	// ErrChecksumMismatch is returned when a downloaded file's checksum doesn't match.
	ErrChecksumMismatch = errors.New("checksum mismatch")

	// ErrEmptyVersion is returned when a version string is empty.
	ErrEmptyVersion = errors.New("version string is empty")
)

// APIError represents an error response from the API.
type APIError struct {
	StatusCode int
	Message    string
	// Code, Field, Reason and Hint are set only for refusals a client can act
	// on, such as code "release_notes_required". Message already includes what
	// Hint says.
	Code   string
	Field  string
	Reason string
	Hint   string
	// SubmissionID names the submission that is in the way, with code
	// "active_submission_exists".
	SubmissionID string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("registry API error %d: %s", e.StatusCode, e.Message)
}

// newAPIError reads the error body of a refused request. A body that is not the
// API's JSON becomes the message as it is.
func newAPIError(status int, body []byte) *APIError {
	var p struct {
		Message string `json:"message"`
		Code    string `json:"code"`
		Field   string `json:"field"`
		Reason  string `json:"reason"`
		Hint    string `json:"hint"`

		SubmissionID string `json:"submission_id"`
	}
	// A detail of another type leaves its field empty and must not lose the
	// message. A body that is not JSON sets no field.
	_ = json.Unmarshal(body, &p)
	if p.Message == "" {
		return &APIError{StatusCode: status, Message: string(body)}
	}
	return &APIError{
		StatusCode: status, Message: p.Message,
		Code: p.Code, Field: p.Field, Reason: p.Reason, Hint: p.Hint, SubmissionID: p.SubmissionID,
	}
}

// IsNotFound returns true if the error is a 404 API error.
func IsNotFound(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == 404
	}
	return false
}

// IsForbidden returns true if the error is a 403 API error.
func IsForbidden(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == 403
	}
	return false
}
