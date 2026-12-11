// Package hosting is the hosting provider integration's core: capacity
// accounting, placement, keys, webhook signing and the API description. It
// holds no state; the HTTP layer loads a Snapshot and acts on the result.
package hosting

import "fmt"

// Error codes returned to integrations. Each one is distinct so a platform
// can react without parsing messages.
const (
	CodeUnauthorized     = "unauthorized"
	CodePermission       = "permission_denied"
	CodeNotFound         = "not_found"
	CodeInvalidRequest   = "invalid_request"
	CodeInvalidConfig    = "invalid_configuration"
	CodeCapacity         = "capacity_unavailable"
	CodeLimitExceeded    = "limit_exceeded"
	CodeApprovalRequired = "approval_required"
	CodeUnsupported      = "unsupported_operation"
	CodeConflict         = "conflict"
	CodeRateLimited      = "rate_limited"
	CodeRuntime          = "runtime_failure"
	CodeDisabled         = "integration_disabled"
)

// Error is a refusal with a code, an HTTP status and a message safe to show.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// HTTPStatus is the status for a code.
func HTTPStatus(code string) int {
	switch code {
	case CodeUnauthorized:
		return 401
	case CodePermission, CodeDisabled:
		return 403
	case CodeNotFound:
		return 404
	case CodeInvalidRequest, CodeInvalidConfig:
		return 422
	case CodeCapacity, CodeLimitExceeded, CodeConflict:
		return 409
	case CodeApprovalRequired:
		return 202
	case CodeUnsupported:
		return 501
	case CodeRateLimited:
		return 429
	default:
		return 500
	}
}

// Errf builds an Error.
func Errf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Status: HTTPStatus(code)}
}
