package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/s-usmonalizoda25/userServiceCinemaProject/internal/models"
)

var (
	ErrNotFound    = errors.New("record not found")
	ErrEmailExists = errors.New("email already exists")
)

// Код ошибки Postgres «нарушение уникальности».
const uniqueViolation = "23505"

type Repository struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) CreateUser(ctx context.Context, u *models.User) (int64, error) {
	var id int64

	query := `INSERT INTO users (name, email, phone, password, age, role)
              VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`

	err := r.pool.QueryRow(ctx, query, u.Name, u.Email, u.Phone, u.Password, u.Age, u.Role).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			return 0, ErrEmailExists
		}
		return 0, fmt.Errorf("insert user: %w", err)
	}

	return id, nil
}

func (r *Repository) GetUser(ctx context.Context, id int64) (*models.User, error) {
	u := &models.User{ID: id}
	// role обязательно выбираем: из неё шлюз берёт права при обновлении токена.
	query := `SELECT name, email, phone, age, role FROM users WHERE id = $1`
	err := r.pool.QueryRow(ctx, query, id).Scan(&u.Name, &u.Email, &u.Phone, &u.Age, &u.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("select user: %w", err)
	}

	return u, nil
}

func (r *Repository) UpdateUser(ctx context.Context, u *models.User) error {
	query := `UPDATE users SET name = $1, phone = $2 WHERE id = $3`
	tag, err := r.pool.Exec(ctx, query, u.Name, u.Phone, u.ID)
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) GetByEmail(ctx context.Context, email string) (*models.User, error) {
	u := &models.User{}
	query := `SELECT id, name, email, phone, password, age, role FROM users WHERE email = $1`
	err := r.pool.QueryRow(ctx, query, email).Scan(&u.ID, &u.Name, &u.Email, &u.Phone, &u.Password, &u.Age, &u.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("select user by email: %w", err)
	}
	return u, nil
}
