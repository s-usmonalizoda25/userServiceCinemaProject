package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/cache"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/models"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/repository"
	"go.uber.org/zap"
)

var (
	// ErrInvalidInput — данные запроса не прошли проверку (сервер отдаёт InvalidArgument).
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidCredentials — неверный email или пароль. Одна ошибка на оба случая,
	// чтобы по ответу нельзя было узнать, зарегистрирован ли email.
	ErrInvalidCredentials = errors.New("invalid email or password")
)

const (
	minAge     = 18
	minNameLen = 2
	userTTL    = time.Hour
)

// UserRepository — то, что сервису нужно от хранилища. Интерфейс позволяет
// подменить базу в тестах.
type UserRepository interface {
	CreateUser(ctx context.Context, u *models.User) (int64, error)
	GetUser(ctx context.Context, id int64) (*models.User, error)
	UpdateUser(ctx context.Context, u *models.User) error
	GetByEmail(ctx context.Context, email string) (*models.User, error)
}

type Hasher interface {
	Hash(password string) (string, error)
	Compare(hashedPass, password string) error
}

type Service struct {
	repo   UserRepository
	cache  cache.ICache
	hasher Hasher
	log    *zap.Logger
}

func New(repo UserRepository, cache cache.ICache, hasher Hasher, log *zap.Logger) *Service {
	return &Service{
		repo:   repo,
		cache:  cache,
		hasher: hasher,
		log:    log,
	}
}

func userKey(id int64) string {
	return fmt.Sprintf("user:%d", id)
}

func (s *Service) CreateUser(ctx context.Context, u *models.User) (int64, error) {
	if u.Age < minAge {
		return 0, fmt.Errorf("%w: user must be at least %d years old", ErrInvalidInput, minAge)
	}
	// Длину считаем в символах, а не в байтах: иначе кириллица считается вдвое длиннее.
	if utf8.RuneCountInString(strings.TrimSpace(u.Name)) < minNameLen {
		return 0, fmt.Errorf("%w: name is too short", ErrInvalidInput)
	}

	hashedPassword, err := s.hasher.Hash(u.Password)
	if err != nil {
		s.log.Error("failed to hash password", zap.Error(err))
		return 0, err
	}
	u.Password = hashedPassword

	id, err := s.repo.CreateUser(ctx, u)
	if err != nil {
		if !errors.Is(err, repository.ErrEmailExists) {
			s.log.Error("failed to create user in db", zap.Error(err))
		}
		return 0, err
	}
	s.log.Info("user created", zap.Int64("id", id))
	return id, nil
}

func (s *Service) GetUser(ctx context.Context, id int64) (*models.User, error) {
	var user models.User
	key := userKey(id)

	if err := s.cache.Get(ctx, key, &user); err == nil {
		return &user, nil
	}

	u, err := s.repo.GetUser(ctx, id)
	if err != nil {
		if !errors.Is(err, repository.ErrNotFound) {
			s.log.Error("failed to get user from db", zap.Int64("id", id), zap.Error(err))
		}
		return nil, err
	}

	if err := s.cache.Save(ctx, key, u, userTTL); err != nil {
		s.log.Warn("failed to save user to cache", zap.Error(err))
	}

	return u, nil
}

func (s *Service) UpdateUser(ctx context.Context, u *models.User) error {
	if utf8.RuneCountInString(strings.TrimSpace(u.Name)) < minNameLen {
		return fmt.Errorf("%w: name is too short", ErrInvalidInput)
	}

	if err := s.repo.UpdateUser(ctx, u); err != nil {
		return err
	}

	// Кэш сбрасываем ПОСЛЕ записи в базу: если сбросить до, параллельный
	// запрос успеет положить в кэш старые данные.
	if err := s.cache.Delete(ctx, userKey(u.ID)); err != nil {
		s.log.Warn("failed to delete user from cache on update", zap.Error(err))
	}
	return nil
}

func (s *Service) Login(ctx context.Context, email, password string) (*models.User, error) {
	user, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}

	if err := s.hasher.Compare(user.Password, password); err != nil {
		return nil, ErrInvalidCredentials
	}

	return user, nil
}
