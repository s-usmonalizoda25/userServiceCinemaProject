package server

import (
	"context"
	"testing"

	userpb "github.com/s-usmonalizoda25/protoCinemaService/gen/user"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/models"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/token"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func ctxWith(userID int64, role int32) context.Context {
	ctx := context.WithValue(context.Background(), userIDKey, userID)
	return context.WithValue(ctx, roleKey, role)
}

func TestCanAccess(t *testing.T) {
	tests := []struct {
		name   string
		ctx    context.Context
		target int64
		want   bool
	}{
		{"own profile", ctxWith(5, models.RoleUser), 5, true},
		{"someone else's profile", ctxWith(5, models.RoleUser), 6, false},
		{"admin sees anyone", ctxWith(1, models.RoleAdmin), 6, true},
		{"no auth info", context.Background(), 6, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canAccess(tt.ctx, tt.target); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func runInterceptor(t *testing.T, method, authHeader string) (context.Context, error) {
	t.Helper()
	ctx := context.Background()
	if authHeader != "" {
		ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("authorization", authHeader))
	}
	var got context.Context
	_, err := AuthInterceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: method},
		func(ctx context.Context, _ interface{}) (interface{}, error) {
			got = ctx
			return nil, nil
		})
	return got, err
}

func TestAuthInterceptor(t *testing.T) {
	t.Setenv("JWT_SECRET_KEY", "test-secret")
	access, refresh, err := token.GenerateTokens(3, models.RoleUser)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := runInterceptor(t, userpb.UserService_Login_FullMethodName, ""); err != nil {
		t.Fatalf("public method must not require token: %v", err)
	}

	ctx, err := runInterceptor(t, userpb.UserService_GetByID_FullMethodName, "Bearer "+access)
	if err != nil {
		t.Fatalf("valid access token rejected: %v", err)
	}
	if id, _ := ctx.Value(userIDKey).(int64); id != 3 {
		t.Fatalf("user id not put into context, got %d", id)
	}

	for name, header := range map[string]string{
		"no token":      "",
		"refresh token": "Bearer " + refresh,
		"garbage":       "Bearer abc",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := runInterceptor(t, userpb.UserService_GetByID_FullMethodName, header)
			if status.Code(err) != codes.Unauthenticated {
				t.Fatalf("want Unauthenticated, got %v", err)
			}
		})
	}
}
