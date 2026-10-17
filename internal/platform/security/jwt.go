package security

import (
	"errors"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type Claims struct {
	TenantID  uuid.UUID `json:"tenantId"`
	SessionID uuid.UUID `json:"sessionId"`
	Role      string    `json:"role"`
	TokenType string    `json:"tokenType"`
	jwt.RegisteredClaims
}
type Tokens struct{ Config config.Config }

func (t Tokens) Issue(tenant, user, session uuid.UUID, role string) (string, error) {
	now := time.Now().UTC()
	claims := Claims{TenantID: tenant, SessionID: session, Role: role, TokenType: "access", RegisteredClaims: jwt.RegisteredClaims{
		Issuer: t.Config.JWTIssuer, Audience: jwt.ClaimStrings{t.Config.JWTAudience}, Subject: user.String(), ID: uuid.NewString(),
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(t.Config.AccessTTL)),
	}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(t.Config.JWTSecret))
}

func (t Tokens) Parse(value string, tenant uuid.UUID) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(value, claims, func(token *jwt.Token) (any, error) { return []byte(t.Config.JWTSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(t.Config.JWTIssuer), jwt.WithAudience(t.Config.JWTAudience), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !token.Valid {
		return nil, errors.New("invalid access token")
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil || id == uuid.Nil || claims.TenantID != tenant || claims.SessionID == uuid.Nil || claims.TokenType != "access" {
		return nil, errors.New("token does not belong to this tenant")
	}
	return claims, nil
}
