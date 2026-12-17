package token

import (
	"errors"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	TypeAccess  = "access"
	TypeRefresh = "refresh"

	accessTTL  = 15 * time.Minute
	refreshTTL = 7 * 24 * time.Hour

	secretEnv = "JWT_SECRET_KEY"
)

var (
	ErrWrongTokenType = errors.New("wrong token type")
	ErrNoSecret       = errors.New(secretEnv + " is not set")
)

// Claims — содержимое наших JWT. Формат полей совпадает с тем, что читает api-gateway.
type Claims struct {
	UserID int64  `json:"user_id"`
	Role   int32  `json:"role"`
	Type   string `json:"type"`
	jwt.RegisteredClaims
}

func secret() ([]byte, error) {
	s := os.Getenv(secretEnv)
	if s == "" {
		// Пустой ключ = любой может подписать токен. Лучше упасть, чем так работать.
		return nil, ErrNoSecret
	}
	return []byte(s), nil
}

// CheckSecret вызывается при старте, чтобы сервис не поднялся без ключа.
func CheckSecret() error {
	_, err := secret()
	return err
}

func sign(key []byte, userID int64, role int32, typ string, ttl time.Duration) (string, error) {
	claims := Claims{
		UserID: userID,
		Role:   role,
		Type:   typ,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
}

func GenerateTokens(userID int64, role int32) (string, string, error) {
	key, err := secret()
	if err != nil {
		return "", "", err
	}

	access, err := sign(key, userID, role, TypeAccess, accessTTL)
	if err != nil {
		return "", "", err
	}
	refresh, err := sign(key, userID, role, TypeRefresh, refreshTTL)
	if err != nil {
		return "", "", err
	}
	return access, refresh, nil
}

// ValidateAccessToken принимает только access-токены: refresh-токен живёт неделю
// и не должен открывать доступ к методам сервиса.
func ValidateAccessToken(tokenString string) (*Claims, error) {
	key, err := secret()
	if err != nil {
		return nil, err
	}

	claims := &Claims{}
	_, err = jwt.ParseWithClaims(
		tokenString,
		claims,
		func(*jwt.Token) (interface{}, error) { return key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}

	if claims.Type != TypeAccess {
		return nil, ErrWrongTokenType
	}
	return claims, nil
}
