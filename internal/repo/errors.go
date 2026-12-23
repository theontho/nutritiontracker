package repo

import (
	"encoding/json"
	"errors"
	"strings"
)

// Sentinel errors mapped by HTTP handlers to status codes:
//   - ErrNotFound   -> 404
//   - ErrForbidden  -> 403
//   - ErrConflict   -> 409
//   - ErrValidation -> 422
//   - ErrBadRequest -> 400
var (
	ErrNotFound   = errors.New("not found")
	ErrForbidden  = errors.New("forbidden")
	ErrConflict   = errors.New("conflict")
	ErrValidation = errors.New("validation error")
	ErrBadRequest = errors.New("bad request")
)

// Error pairs a sentinel Kind with a human-readable Detail message suitable for API responses.
type Error struct {
	Kind   error
	Detail string
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return e.Detail
	}
	if e.Kind != nil {
		return e.Kind.Error()
	}
	return "repository error"
}

func (e *Error) Unwrap() error {
	return e.Kind
}

func NotFound(detail string) error {
	return &Error{Kind: ErrNotFound, Detail: detail}
}

func Forbidden(detail string) error {
	return &Error{Kind: ErrForbidden, Detail: detail}
}

func Conflict(detail string) error {
	return &Error{Kind: ErrConflict, Detail: detail}
}

func Validation(detail string) error {
	return &Error{Kind: ErrValidation, Detail: detail}
}

func BadRequest(detail string) error {
	return &Error{Kind: ErrBadRequest, Detail: detail}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed")
}

func decodeStringSlice(raw string) ([]string, error) {
	if raw == "" || raw == "[]" {
		return []string{}, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return []string{}, nil
	}
	return out, nil
}

func decodeInt64Slice(raw string) ([]int64, error) {
	if raw == "" || raw == "[]" {
		return []int64{}, nil
	}
	var out []int64
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if out == nil {
		return []int64{}, nil
	}
	return out, nil
}
