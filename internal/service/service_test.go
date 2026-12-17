package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/cache"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/models"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/repository"
	"go.uber.org/zap"
)

// fakeRepo — хранилище в памяти вместо Postgres.
type fakeRepo struct {
	users   map[int64]*models.User
	nextID  int64
	gets    int
	updates int
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: map[int64]*models.User{}, nextID: 1}
}

func (r *fakeRepo) CreateUser(_ context.Context, u *models.User) (int64, error) {
	for _, existing := range r.users {
		if existing.Email == u.Email {
			return 0, repository.ErrEmailExists
		}
	}
	id := r.nextID
	r.nextID++
	cp := *u
	cp.ID = id
	r.users[id] = &cp
	return id, nil
}

func (r *fakeRepo) GetUser(_ context.Context, id int64) (*models.User, error) {
	r.gets++
	u, ok := r.users[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *u
	cp.Password = "" // настоящий GetUser не выбирает пароль
	return &cp, nil
}

func (r *fakeRepo) UpdateUser(_ context.Context, u *models.User) error {
	r.updates++
	existing, ok := r.users[u.ID]
	if !ok {
		return repository.ErrNotFound
	}
	existing.Name, existing.Phone = u.Name, u.Phone
	return nil
}

func (r *fakeRepo) GetByEmail(_ context.Context, email string) (*models.User, error) {
	for _, u := range r.users {
		if u.Email == email {
			cp := *u
			return &cp, nil
		}
	}
	return nil, repository.ErrNotFound
}

// fakeCache — кэш в памяти, хранит JSON как настоящий Redis-кэш.
type fakeCache struct{ data map[string][]byte }

func newFakeCache() *fakeCache { return &fakeCache{data: map[string][]byte{}} }

func (c *fakeCache) Save(_ context.Context, key string, v any, _ time.Duration) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.data[key] = b
	return nil
}

func (c *fakeCache) Get(_ context.Context, key string, v any) error {
	b, ok := c.data[key]
	if !ok {
		return cache.ErrNotFound
	}
	return json.Unmarshal(b, v)
}

func (c *fakeCache) Delete(_ context.Context, key string) error {
	delete(c.data, key)
	return nil
}

// plainHasher — «хеш» с префиксом, чтобы тесты не тратили время на bcrypt.
type plainHasher struct{}

func (plainHasher) Hash(p string) (string, error) { return "hashed:" + p, nil }
func (plainHasher) Compare(h, p string) error {
	if h != "hashed:"+p {
		return errors.New("mismatch")
	}
	return nil
}

func newTestService() (*Service, *fakeRepo, *fakeCache) {
	repo, c := newFakeRepo(), newFakeCache()
	return New(repo, c, plainHasher{}, zap.NewNop()), repo, c
}

func validUser() *models.User {
	return &models.User{Name: "Сухроб", Email: "a@b.c", Password: "secret1", Age: 20, Role: models.RoleUser}
}

func TestCreateUser_Validation(t *testing.T) {
	tests := []struct {
		name   string
		modify func(u *models.User)
	}{
		{"too young", func(u *models.User) { u.Age = 17 }},
		{"empty name", func(u *models.User) { u.Name = "  " }},
		{"one letter cyrillic name", func(u *models.User) { u.Name = "Я" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, _, _ := newTestService()
			u := validUser()
			tt.modify(u)
			if _, err := svc.CreateUser(context.Background(), u); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("want ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestCreateUser_HashesPasswordAndRejectsDuplicate(t *testing.T) {
	svc, repo, _ := newTestService()

	id, err := svc.CreateUser(context.Background(), validUser())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := repo.users[id].Password; got != "hashed:secret1" {
		t.Fatalf("password must be stored hashed, got %q", got)
	}

	if _, err := svc.CreateUser(context.Background(), validUser()); !errors.Is(err, repository.ErrEmailExists) {
		t.Fatalf("want ErrEmailExists, got %v", err)
	}
}

func TestGetUser_KeepsRoleAndUsesCache(t *testing.T) {
	svc, repo, _ := newTestService()
	u := validUser()
	u.Role = models.RoleAdmin
	id, _ := svc.CreateUser(context.Background(), u)

	for i := 0; i < 2; i++ {
		got, err := svc.GetUser(context.Background(), id)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// Регрессия: раньше роль терялась, и после refresh токен получал роль 0.
		if got.Role != models.RoleAdmin {
			t.Fatalf("role lost: got %d", got.Role)
		}
		if got.Password != "" {
			t.Fatal("password hash must not leave the service through cache")
		}
	}
	if repo.gets != 1 {
		t.Fatalf("second call must be served from cache, db calls = %d", repo.gets)
	}
}

func TestGetUser_NotFound(t *testing.T) {
	svc, _, _ := newTestService()
	if _, err := svc.GetUser(context.Background(), 42); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpdateUser_InvalidatesCache(t *testing.T) {
	svc, _, c := newTestService()
	id, _ := svc.CreateUser(context.Background(), validUser())
	_, _ = svc.GetUser(context.Background(), id) // кладём в кэш

	err := svc.UpdateUser(context.Background(), &models.User{ID: id, Name: "Новое имя", Phone: "+992900000000"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := c.data[userKey(id)]; ok {
		t.Fatal("cache must be cleared after update")
	}
	got, _ := svc.GetUser(context.Background(), id)
	if got.Name != "Новое имя" {
		t.Fatalf("got stale name %q", got.Name)
	}
}

func TestUpdateUser_NotFound(t *testing.T) {
	svc, _, _ := newTestService()
	err := svc.UpdateUser(context.Background(), &models.User{ID: 99, Name: "Имя"})
	if !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestLogin(t *testing.T) {
	svc, _, _ := newTestService()
	_, _ = svc.CreateUser(context.Background(), validUser())

	if _, err := svc.Login(context.Background(), "a@b.c", "secret1"); err != nil {
		t.Fatalf("valid login failed: %v", err)
	}
	// Неизвестный email и неверный пароль должны давать одинаковую ошибку.
	if _, err := svc.Login(context.Background(), "a@b.c", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: want ErrInvalidCredentials, got %v", err)
	}
	if _, err := svc.Login(context.Background(), "nobody@b.c", "secret1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown email: want ErrInvalidCredentials, got %v", err)
	}
}
