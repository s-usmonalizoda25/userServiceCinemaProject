package server

import (
	"context"
	"errors"
	"strings"

	userpb "github.com/s-usmonalizoda25/protoCinemaService/gen/user"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/models"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/repository"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/service"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/token"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type ctxKey string

const (
	userIDKey ctxKey = "user_id"
	roleKey   ctxKey = "role"
)

// Методы, которые доступны без токена.
var publicMethods = map[string]bool{
	userpb.UserService_Add_FullMethodName:   true,
	userpb.UserService_Login_FullMethodName: true,
}

type Server struct {
	userpb.UnimplementedUserServiceServer
	log *zap.Logger
	svc *service.Service
}

func New(log *zap.Logger, svc *service.Service) *Server {
	return &Server{
		log: log,
		svc: svc,
	}
}

// toStatus переводит ошибки сервиса в gRPC-коды. Внутренние детали наружу не отдаём.
func (s *Server) toStatus(err error) error {
	switch {
	case errors.Is(err, service.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, repository.ErrEmailExists):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, repository.ErrNotFound):
		return status.Error(codes.NotFound, "user not found")
	case errors.Is(err, service.ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, err.Error())
	default:
		s.log.Error("internal error", zap.Error(err))
		return status.Error(codes.Internal, "internal error")
	}
}

// canAccess — пользователь может работать только со своим профилем, админ — с любым.
func canAccess(ctx context.Context, targetID int64) bool {
	callerID, ok := ctx.Value(userIDKey).(int64)
	if !ok {
		return false
	}
	role, _ := ctx.Value(roleKey).(int32)
	return role == models.RoleAdmin || callerID == targetID
}

func (s *Server) Add(ctx context.Context, req *userpb.CreateUserRequest) (*userpb.CreateUserResponse, error) {
	user := &models.User{
		Name:     req.Name,
		Email:    req.Email,
		Phone:    req.Phone,
		Password: req.Password,
		Age:      req.Age,
		Role:     models.RoleUser,
	}

	id, err := s.svc.CreateUser(ctx, user)
	if err != nil {
		return nil, s.toStatus(err)
	}

	return &userpb.CreateUserResponse{Id: id}, nil
}

func (s *Server) GetByID(ctx context.Context, req *userpb.GetUserRequest) (*userpb.GetUserResponse, error) {
	if !canAccess(ctx, req.Id) {
		return nil, status.Error(codes.PermissionDenied, "access denied")
	}

	user, err := s.svc.GetUser(ctx, req.Id)
	if err != nil {
		return nil, s.toStatus(err)
	}

	return &userpb.GetUserResponse{
		Id:    user.ID,
		Name:  user.Name,
		Email: user.Email,
		Phone: user.Phone,
		Age:   user.Age,
		Role:  userpb.UserRole(user.Role),
	}, nil
}

func (s *Server) Update(ctx context.Context, req *userpb.UpdateUserRequest) (*userpb.UpdateUserResponse, error) {
	if !canAccess(ctx, req.Id) {
		return nil, status.Error(codes.PermissionDenied, "access denied")
	}

	user := &models.User{
		ID:    req.Id,
		Name:  req.Name,
		Phone: req.Phone,
	}

	if err := s.svc.UpdateUser(ctx, user); err != nil {
		return nil, s.toStatus(err)
	}
	return &userpb.UpdateUserResponse{Code: 200, Message: "success"}, nil
}

func (s *Server) Login(ctx context.Context, req *userpb.LoginRequest) (*userpb.LoginResponse, error) {
	user, err := s.svc.Login(ctx, req.Email, req.Password)
	if err != nil {
		return nil, s.toStatus(err)
	}

	accessToken, refreshToken, err := token.GenerateTokens(user.ID, user.Role)
	if err != nil {
		s.log.Error("failed to generate tokens", zap.Error(err))
		return nil, status.Error(codes.Internal, "failed to generate tokens")
	}

	return &userpb.LoginResponse{
		Id:           user.ID,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		Role:         user.Role,
	}, nil
}

// AuthInterceptor проверяет access-токен и кладёт id и роль пользователя в контекст.
func AuthInterceptor(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	if publicMethods[info.FullMethod] {
		return handler(ctx, req)
	}

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "metadata is not provided")
	}

	values := md.Get("authorization")
	if len(values) == 0 {
		return nil, status.Error(codes.Unauthenticated, "authorization token is not provided")
	}

	tokenString := strings.TrimPrefix(values[0], "Bearer ")

	claims, err := token.ValidateAccessToken(tokenString)
	if err != nil {
		// Причину не раскрываем клиенту — только общий ответ.
		return nil, status.Error(codes.Unauthenticated, "invalid token")
	}

	ctx = context.WithValue(ctx, userIDKey, claims.UserID)
	ctx = context.WithValue(ctx, roleKey, claims.Role)

	return handler(ctx, req)
}
