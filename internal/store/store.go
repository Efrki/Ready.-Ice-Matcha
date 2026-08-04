// Пакет store — весь доступ к БД в одном месте.
// Хендлеры не пишут SQL сами: так запросы легко найти и поменять.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrNotFound   = errors.New("не найдено")
	ErrEmailTaken = errors.New("e-mail уже зарегистрирован")
)

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store { return &Store{db: db} }

// ------------------------------------------------------------
// Пользователи
// ------------------------------------------------------------

type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Role  string `json:"role"`
}

// CreateUser регистрирует пользователя. pd_consent_at = now(): согласие
// на обработку ПД (152-ФЗ) даётся чекбоксом в момент регистрации.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash, name string) (User, error) {
	const q = `
		INSERT INTO users (email, password_hash, name, pd_consent_at)
		VALUES ($1, $2, $3, now())
		RETURNING id, email, name, coalesce(phone, ''), role`
	var u User
	err := s.db.QueryRowContext(ctx, q, email, passwordHash, name).
		Scan(&u.ID, &u.Email, &u.Name, &u.Phone, &u.Role)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
			return User{}, ErrEmailTaken
		}
		return User{}, err
	}
	return u, nil
}

// UserByEmail возвращает пользователя и его bcrypt-хэш для проверки пароля.
func (s *Store) UserByEmail(ctx context.Context, email string) (User, string, error) {
	// is_active: уволенный сотрудник не входит. Ответ вызывающему будет
	// такой же, как «нет такого e-mail» — снаружи разницы не видно.
	const q = `
		SELECT id, email, name, coalesce(phone, ''), role, password_hash
		FROM users WHERE email = $1 AND is_active`
	var (
		u    User
		hash string
	)
	err := s.db.QueryRowContext(ctx, q, email).
		Scan(&u.ID, &u.Email, &u.Name, &u.Phone, &u.Role, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrNotFound
	}
	if err != nil {
		return User{}, "", err
	}
	return u, hash, nil
}

// ------------------------------------------------------------
// Сессии
// ------------------------------------------------------------

func (s *Store) CreateSession(ctx context.Context, token string, userID int64, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token, user_id, expires_at) VALUES ($1, $2, $3)`,
		token, userID, expiresAt)
	return err
}

// UserByToken находит пользователя по живой (непросроченной) сессии.
func (s *Store) UserByToken(ctx context.Context, token string) (User, error) {
	const q = `
		SELECT u.id, u.email, u.name, coalesce(u.phone, ''), u.role
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token = $1 AND s.expires_at > now() AND u.is_active`
	var u User
	err := s.db.QueryRowContext(ctx, q, token).
		Scan(&u.ID, &u.Email, &u.Name, &u.Phone, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return u, nil
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token = $1`, token)
	return err
}

// DeleteExpiredSessions — уборка; вызывается при каждом входе.
func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
	return err
}
