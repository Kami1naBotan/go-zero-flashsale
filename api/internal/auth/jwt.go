package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "flashsale"

func Issue(subject, secret string, expireSeconds int64) (string, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" || len(secret) < 16 {
		return "", errors.New("invalid jwt subject or secret")
	}
	if expireSeconds <= 0 {
		expireSeconds = 3600
	}
	now := time.Now()
	claims := &jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   subject,
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now.Add(-5 * time.Second)),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(expireSeconds) * time.Second)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func User(r *http.Request, secret string) (string, error) {
	if len(secret) < 16 {
		return "", errors.New("jwt secret is not configured")
	}
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", jwt.ErrTokenMalformed
	}

	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(
		parts[1],
		claims,
		func(token *jwt.Token) (any, error) {
			return []byte(secret), nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
	)
	if err != nil || !token.Valid {
		if err == nil {
			err = jwt.ErrTokenInvalidClaims
		}
		return "", err
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return "", jwt.ErrTokenMalformed
	}
	return claims.Subject, nil
}
