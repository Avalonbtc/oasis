package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/domain"
)

type healthOutput struct {
	Body struct {
		Status string `json:"status"`
		Time   string `json:"time"`
	}
}

type webLoginInput struct {
	Body struct {
		Username string `json:"username" minLength:"1" doc:"Administrator username"`
		Password string `json:"password" minLength:"1" doc:"Administrator password"`
	}
}

type webLoginOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		User      domain.User `json:"user"`
		CSRFToken string      `json:"csrf_token"`
		ExpiresAt time.Time   `json:"expires_at"`
	}
}

type csrfInput struct {
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
}

type meOutput struct {
	Body struct {
		UserID          string          `json:"user_id"`
		Username        string          `json:"username"`
		Role            domain.UserRole `json:"role"`
		AuthKind        domain.AuthKind `json:"auth_kind"`
		CSRFToken       string          `json:"csrf_token,omitempty"`
		DeviceSessionID string          `json:"device_session_id,omitempty"`
	}
}

type deviceLoginInput struct {
	Body struct {
		Username   string                `json:"username" minLength:"1"`
		Password   string                `json:"password" minLength:"1"`
		DeviceName string                `json:"device_name" minLength:"1" maxLength:"120"`
		Platform   domain.DevicePlatform `json:"platform" enum:"ios,android,pwa"`
	}
}

type deviceRefreshInput struct {
	Body struct {
		RefreshToken string `json:"refresh_token" minLength:"1"`
	}
}

type deviceTokensOutput struct {
	Body struct {
		User             domain.User `json:"user"`
		DeviceSessionID  string      `json:"device_session_id"`
		AccessToken      string      `json:"access_token"`
		AccessExpiresAt  time.Time   `json:"access_expires_at"`
		RefreshToken     string      `json:"refresh_token"`
		RefreshExpiresAt time.Time   `json:"refresh_expires_at"`
	}
}

type listDevicesOutput struct {
	Body struct {
		Devices []domain.DeviceSession `json:"devices"`
	}
}

type deleteByIDInput struct {
	ID        string `path:"id" doc:"Resource UUID"`
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
}

type upsertPushTokenInput struct {
	Body struct {
		Platform    domain.PushPlatform `json:"platform" enum:"ios,android"`
		PushToken   string              `json:"push_token" minLength:"1"`
		APNSSandbox bool                `json:"apns_sandbox,omitempty"`
	}
}

type listTokensOutput struct {
	Body struct {
		Tokens []domain.APIToken `json:"tokens"`
	}
}

type createTokenInput struct {
	CSRFToken string `header:"X-CSRF-Token" doc:"Required for cookie-authenticated mutating requests"`
	Body      struct {
		Name string `json:"name" minLength:"1" maxLength:"120"`
	}
}

type createTokenOutput struct {
	Body struct {
		Token     domain.APIToken `json:"token"`
		Plaintext string          `json:"token_value" doc:"Shown only once upon creation"`
	}
}

func (s *server) registerAuthRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "health",
		Method:      http.MethodGet,
		Path:        "/api/v1/health",
		Summary:     "Health check",
		Tags:        []string{"system"},
	}, func(_ context.Context, _ *struct{}) (*healthOutput, error) {
		out := &healthOutput{}
		out.Body.Status = "ok"
		out.Body.Time = s.now().UTC().Format(time.RFC3339Nano)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "web-login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Browser login (HttpOnly cookie + CSRF)",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, in *webLoginInput) (*webLoginOutput, error) {
		res, err := s.auth.WebLogin(ctx, ClientIP(ctx), in.Body.Username, in.Body.Password)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &webLoginOutput{}
		out.SetCookie = http.Cookie{
			Name:     SessionCookieName,
			Value:    res.SessionToken,
			Path:     "/",
			HttpOnly: true,
			Secure:   !s.cfg.InsecureCookie,
			SameSite: http.SameSiteStrictMode,
			Expires:  res.ExpiresAt,
		}
		out.Body.User = res.User
		out.Body.CSRFToken = res.CSRFToken
		out.Body.ExpiresAt = res.ExpiresAt
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "web-logout",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/logout",
		Summary:       "Browser logout",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"cookieAuth": {}}},
	}, func(ctx context.Context, in *csrfInput) (*struct {
		SetCookie http.Cookie `header:"Set-Cookie"`
	}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if ac.Principal.Kind != domain.AuthKindWeb {
			return nil, mapDomainError(domain.NewError(domain.ErrForbidden, "web session required"), s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.auth.WebLogout(ctx, ac.SessionToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &struct {
			SetCookie http.Cookie `header:"Set-Cookie"`
		}{
			SetCookie: http.Cookie{
				Name:     SessionCookieName,
				Value:    "",
				Path:     "/",
				HttpOnly: true,
				Secure:   !s.cfg.InsecureCookie,
				SameSite: http.SameSiteStrictMode,
				MaxAge:   -1,
			},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "auth-me",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "Get current authenticated identity",
		Tags:        []string{"auth"},
		Security:    []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*meOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &meOutput{}
		out.Body.UserID = ac.Principal.UserID
		out.Body.Username = ac.Principal.Username
		out.Body.Role = ac.Principal.Role.Normalize()
		out.Body.AuthKind = ac.Principal.Kind
		out.Body.CSRFToken = ac.CSRFToken
		out.Body.DeviceSessionID = ac.Principal.DeviceSessionID
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "device-login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/device/login",
		Summary:     "Mobile / PWA device login",
		Tags:        []string{"auth-device"},
	}, func(ctx context.Context, in *deviceLoginInput) (*deviceTokensOutput, error) {
		res, err := s.auth.DeviceLogin(ctx, ClientIP(ctx), in.Body.Username, in.Body.Password, in.Body.DeviceName, in.Body.Platform)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if s.notify != nil && res.User.ID != "" {
			_ = s.notify.EnsureDefaultRule(ctx, res.User.ID)
		}
		return toDeviceTokensOutput(res), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "device-refresh",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/device/refresh",
		Summary:     "Rotate device refresh token and issue new access JWT",
		Tags:        []string{"auth-device"},
	}, func(ctx context.Context, in *deviceRefreshInput) (*deviceTokensOutput, error) {
		res, err := s.auth.DeviceRefresh(ctx, in.Body.RefreshToken)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if s.notify != nil && res.User.ID != "" {
			_ = s.notify.EnsureDefaultRule(ctx, res.User.ID)
		}
		return toDeviceTokensOutput(res), nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "device-logout",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/device/logout",
		Summary:       "Revoke the current mobile / PWA device session",
		Tags:          []string{"auth-device"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if ac.Principal.Kind != domain.AuthKindDevice || ac.Principal.DeviceSessionID == "" {
			return nil, mapDomainError(domain.NewError(domain.ErrForbidden, "device session bearer token required"), s.logger)
		}
		if err := s.auth.RevokeDevice(ctx, ac.Principal.UserID, ac.Principal.DeviceSessionID, ac.Principal.Username); err != nil {
			if domain.IsCode(err, domain.ErrNotFound) {
				return nil, nil
			}
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-devices",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/devices",
		Summary:     "List active device sessions",
		Tags:        []string{"auth-device"},
		Security:    []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*listDevicesOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		devices, err := s.auth.ListDevices(ctx, ac.Principal.UserID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listDevicesOutput{}
		out.Body.Devices = devices
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "revoke-device",
		Method:        http.MethodDelete,
		Path:          "/api/v1/auth/devices/{id}",
		Summary:       "Revoke a single device session",
		Tags:          []string{"auth-device"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}},
	}, func(ctx context.Context, in *deleteByIDInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.auth.RevokeDevice(ctx, ac.Principal.UserID, in.ID, ac.Principal.Username); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "upsert-device-push-token",
		Method:        http.MethodPut,
		Path:          "/api/v1/auth/devices/current/push-token",
		Summary:       "Register or update APNs / FCM push token for the current device session",
		Tags:          []string{"auth-device"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"bearerAuth": {}}},
	}, func(ctx context.Context, in *upsertPushTokenInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if ac.Principal.Kind != domain.AuthKindDevice || ac.Principal.DeviceSessionID == "" {
			return nil, mapDomainError(domain.NewError(domain.ErrForbidden, "device session bearer token required"), s.logger)
		}
		if err := s.auth.UpsertPushToken(ctx, ac.Principal.UserID, ac.Principal.DeviceSessionID, in.Body.Platform, in.Body.PushToken, in.Body.APNSSandbox); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-api-tokens",
		Method:      http.MethodGet,
		Path:        "/api/v1/tokens",
		Summary:     "List active API tokens",
		Tags:        []string{"tokens"},
		Security:    []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*listTokensOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		tokens, err := s.auth.ListAPITokens(ctx, ac.Principal.UserID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &listTokensOutput{}
		out.Body.Tokens = tokens
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "create-api-token",
		Method:        http.MethodPost,
		Path:          "/api/v1/tokens",
		Summary:       "Create an API token for MCP or automation scripts",
		Tags:          []string{"tokens"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}},
	}, func(ctx context.Context, in *createTokenInput) (*createTokenOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		created, err := s.auth.CreateAPIToken(ctx, ac.Principal.UserID, ac.Principal.Username, in.Body.Name)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &createTokenOutput{}
		out.Body.Token = created.Token
		out.Body.Plaintext = created.Plaintext
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-api-token",
		Method:        http.MethodDelete,
		Path:          "/api/v1/tokens/{id}",
		Summary:       "Revoke an API token",
		Tags:          []string{"tokens"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}},
	}, func(ctx context.Context, in *deleteByIDInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := s.auth.RevokeAPIToken(ctx, ac.Principal.UserID, ac.Principal.Username, in.ID); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return nil, nil
	})
}

func toDeviceTokensOutput(res auth.DeviceTokensResult) *deviceTokensOutput {
	out := &deviceTokensOutput{}
	out.Body.User = res.User
	out.Body.DeviceSessionID = res.DeviceSessionID
	out.Body.AccessToken = res.AccessToken
	out.Body.AccessExpiresAt = res.AccessExpiresAt
	out.Body.RefreshToken = res.RefreshToken
	out.Body.RefreshExpiresAt = res.RefreshExpiresAt
	return out
}
