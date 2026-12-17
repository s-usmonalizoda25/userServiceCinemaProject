package token

import (
	"errors"
	"testing"
)

func TestValidateAccessToken(t *testing.T) {
	t.Setenv(secretEnv, "test-secret")

	access, refresh, err := GenerateTokens(7, 2)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}

	claims, err := ValidateAccessToken(access)
	if err != nil {
		t.Fatalf("access token rejected: %v", err)
	}
	if claims.UserID != 7 || claims.Role != 2 {
		t.Fatalf("wrong claims: %+v", claims)
	}

	// refresh-токен не должен проходить как access.
	if _, err := ValidateAccessToken(refresh); !errors.Is(err, ErrWrongTokenType) {
		t.Fatalf("refresh token must be rejected, got %v", err)
	}
}

func TestValidateAccessToken_WrongSecret(t *testing.T) {
	t.Setenv(secretEnv, "one")
	access, _, err := GenerateTokens(1, 1)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv(secretEnv, "two")
	if _, err := ValidateAccessToken(access); err == nil {
		t.Fatal("token signed with another key must be rejected")
	}
}

func TestEmptySecret(t *testing.T) {
	t.Setenv(secretEnv, "")
	if err := CheckSecret(); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("want ErrNoSecret, got %v", err)
	}
	if _, _, err := GenerateTokens(1, 1); err == nil {
		t.Fatal("must not sign tokens with empty secret")
	}
}
