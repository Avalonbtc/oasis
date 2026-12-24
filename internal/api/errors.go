package api

import (
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/domain"
)

// mapDomainError converts a domain error into a Huma HTTP status error,
// ensuring internal implementation details never leak to API clients.
func mapDomainError(err error, logger *slog.Logger) error {
	if err == nil {
		return nil
	}
	de, ok := domain.AsError(err)
	if !ok {
		if logger != nil {
			logger.Error("unhandled internal error", "err", err)
		}
		return huma.Error500InternalServerError("internal server error")
	}

	switch de.Code {
	case domain.ErrValidation:
		return huma.Error400BadRequest(de.Message)
	case domain.ErrUnauthorized, domain.ErrInvalidCredentials, domain.ErrTokenExpired, domain.ErrTokenRevoked, domain.ErrRefreshReuse:
		return huma.Error401Unauthorized(de.Message)
	case domain.ErrForbidden, domain.ErrCSRFInvalid:
		return huma.Error403Forbidden(de.Message)
	case domain.ErrNotFound:
		return huma.Error404NotFound(de.Message)
	case domain.ErrConflict:
		return huma.Error409Conflict(de.Message)
	case domain.ErrRateLimited:
		return huma.NewError(http.StatusTooManyRequests, de.Message)
	default:
		if logger != nil {
			logger.Error("internal domain error", "code", de.Code, "msg", de.Message, "err", de.Err)
		}
		return huma.Error500InternalServerError("internal server error")
	}
}
