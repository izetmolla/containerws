package novnc

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/izetmolla/goauth"
)

// panelAuthCookie carries the panel JWT for subsequent /novnc asset + WS
// requests after a Bearer-authenticated first request. Browser sessions use
// the WEB session cookie instead of putting the JWT in the URL.
const panelAuthCookie = "cws_novnc_auth"

// resolvePanelUser returns the authenticated panel user for /novnc requests.
//
// Accepts either:
//   - WEB session cookie (cnf.id) from a full browser sign-in
//   - Bearer JWT / Path=/novnc cookie
//
// Query and Referer access_token values are ignored so VNC URLs stay small
// enough for production proxy request headers.
func (cc *Controller) resolvePanelUser(ctx fiber.Ctx) (*goauth.AuthData, error) {
	auth := cc.app.Authorization()
	if auth == nil {
		return nil, errUnauthorized
	}

	if data, err := auth.GetAuthDataWEB(ctx, ctx.Context()); err == nil && data.UserID != "" {
		return &data, nil
	}

	if raw := extractAccessToken(ctx); raw != "" {
		if data, err := cc.authDataFromJWT(raw); err == nil && data != nil && data.UserID != "" {
			cc.rememberPanelAuth(ctx, raw)
			return data, nil
		}
	}

	return nil, errUnauthorized
}

func extractAccessToken(ctx fiber.Ctx) string {
	if auth := strings.TrimSpace(ctx.Get(fiber.HeaderAuthorization)); auth != "" {
		const prefix = "Bearer "
		if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
			return strings.TrimSpace(auth[len(prefix):])
		}
	}
	if t := strings.TrimSpace(ctx.Cookies(panelAuthCookie)); t != "" {
		return t
	}
	return ""
}

func (cc *Controller) rememberPanelAuth(ctx fiber.Ctx, token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	ctx.Cookie(&fiber.Cookie{
		Name:     panelAuthCookie,
		Value:    token,
		Path:     Prefix,
		HTTPOnly: true,
		Secure:   strings.EqualFold(ctx.Protocol(), "https"),
		SameSite: "Lax",
		MaxAge:   60 * 60 * 12,
	})
}

func (cc *Controller) authDataFromJWT(raw string) (*goauth.AuthData, error) {
	secret := cc.jwtSecret()
	if secret == "" {
		return nil, errUnauthorized
	}

	token, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errUnauthorized
		}
		return []byte(secret), nil
	})
	if err != nil || token == nil || !token.Valid {
		return nil, errUnauthorized
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errUnauthorized
	}

	userID := stringClaim(claims, "user_id")
	if userID == "" {
		return nil, errUnauthorized
	}
	roles := []string{}
	switch v := claims["roles"].(type) {
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				roles = append(roles, s)
			}
		}
	case []string:
		roles = append(roles, v...)
	}

	return &goauth.AuthData{
		SessionID: stringClaim(claims, "session_id"),
		UserID:    userID,
		Roles:     roles,
	}, nil
}

func (cc *Controller) jwtSecret() string {
	if auth := cc.app.Authorization(); auth != nil {
		if inner := auth.Unwrap(); inner != nil {
			if s := strings.TrimSpace(inner.JWTSecret); s != "" {
				return s
			}
		}
	}
	if cfg := cc.app.ServerConfig(); cfg != nil {
		return strings.TrimSpace(cfg.JWT_SECRET)
	}
	return ""
}

func stringClaim(claims jwt.MapClaims, key string) string {
	v, ok := claims[key]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// stripAccessTokenQuery removes access_token from a request URI before proxying
// upstream so the JWT is not leaked to websockify/noVNC.
func stripAccessTokenQuery(requestURI string) string {
	pathPart := requestURI
	query := ""
	if before, after, ok := strings.Cut(requestURI, "?"); ok {
		pathPart = before
		query = after
	}
	if query == "" || !strings.Contains(query, "access_token=") {
		return requestURI
	}
	parts := strings.Split(query, "&")
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.HasPrefix(p, "access_token=") {
			continue
		}
		kept = append(kept, p)
	}
	if len(kept) == 0 {
		return pathPart
	}
	return pathPart + "?" + strings.Join(kept, "&")
}
