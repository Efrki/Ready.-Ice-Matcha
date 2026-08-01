package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrInviteExpired — ссылка протухла или ей уже воспользовались.
	ErrInviteExpired = errors.New("приглашение недействительно")
	// ErrLastAdmin — попытка снять роль/уволить последнего админа.
	// Без этой проверки в панель можно закрыть себе вход навсегда.
	ErrLastAdmin = errors.New("это последний администратор")
)

// inviteTTL — сколько живёт ссылка приглашения. Три дня: человеку хватает,
// а забытая в чужой почте ссылка не остаётся рабочей вечно.
const inviteTTL = 72 * time.Hour

// hashToken — SHA-256 в hex. Токен приглашения хранится только в таком
// виде, как пароль: из базы его не восстановить.
//
// Почему здесь хватает SHA-256, а для паролей нужен bcrypt: токен мы
// генерируем сами и он полностью случайный (256 бит), перебирать его
// бессмысленно. Пароль придумывает человек — там перебор реален,
// поэтому нужна намеренно медленная функция.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ------------------------------------------------------------
// Найм
// ------------------------------------------------------------

type StaffInvite struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateStaffInvite выписывает одноразовую ссылку на найм и возвращает
// её токен. В базу уходит только хэш — открытый токен существует
// ровно один раз, в ответе этого вызова.
func (s *Store) CreateStaffInvite(ctx context.Context, email, role string, createdBy int64) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback() //nolint:errcheck

	// Приглашение — только для нового человека. Действующему сотруднику
	// роль меняют в списке, а не повторным наймом.
	var exists bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)`, email).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return "", ErrEmailTaken
	}

	// Повторное приглашение на тот же адрес отзывает предыдущее:
	// старая ссылка перестаёт работать.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM staff_invites WHERE email = $1 AND accepted_at IS NULL`, email); err != nil {
		return "", err
	}

	token := rand.Text() // криптослучайный, как токен сессии
	_, err = tx.ExecContext(ctx, `
		INSERT INTO staff_invites (email, role, token_hash, created_by, expires_at)
		VALUES ($1, $2, $3, $4, now() + $5::interval)`,
		email, role, hashToken(token), createdBy, inviteTTL.String())
	if err != nil {
		return "", err
	}

	// Письмо со ссылкой — задачей в той же транзакции. Открытый токен
	// приходится положить в задачу: в staff_invites лежит только хэш,
	// и восстановить ссылку позже нельзя. Из очереди он пропадает сразу
	// после отправки — см. MarkOutboxSent.
	if err := enqueueOutbox(ctx, tx, TopicStaffInvited,
		StaffInvitedPayload{Email: email, Role: role, Token: token}); err != nil {
		return "", err
	}
	return token, tx.Commit()
}

// AcceptStaffInvite создаёт сотрудника по ссылке из приглашения.
// Проверка «жива ли ссылка» и создание пользователя — одна транзакция,
// иначе по одной ссылке можно зарегистрироваться дважды.
func (s *Store) AcceptStaffInvite(ctx context.Context, token, name, passwordHash string) (User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback() //nolint:errcheck

	var (
		inviteID int64
		email    string
		role     string
	)
	// FOR UPDATE: два одновременных перехода по ссылке не создадут
	// двух пользователей — второй дождётся и увидит accepted_at.
	err = tx.QueryRowContext(ctx, `
		SELECT id, email, role FROM staff_invites
		WHERE token_hash = $1 AND accepted_at IS NULL AND expires_at > now()
		FOR UPDATE`, hashToken(token)).Scan(&inviteID, &email, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrInviteExpired
	}
	if err != nil {
		return User{}, err
	}

	var u User
	err = tx.QueryRowContext(ctx, `
		INSERT INTO users (email, password_hash, name, role, pd_consent_at)
		VALUES ($1, $2, $3, $4, now())
		RETURNING id, email, name, coalesce(phone, ''), role`,
		email, passwordHash, name, role).
		Scan(&u.ID, &u.Email, &u.Name, &u.Phone, &u.Role)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return User{}, ErrEmailTaken
		}
		return User{}, err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE staff_invites SET accepted_at = now(), accepted_by = $2
		WHERE id = $1`, inviteID, u.ID); err != nil {
		return User{}, err
	}
	return u, tx.Commit()
}

// InviteEmail подсказывает приглашённому, на какой адрес выписана ссылка —
// чтобы он видел это до ввода пароля.
func (s *Store) InviteEmail(ctx context.Context, token string) (email, role string, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT email, role FROM staff_invites
		WHERE token_hash = $1 AND accepted_at IS NULL AND expires_at > now()`,
		hashToken(token)).Scan(&email, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrInviteExpired
	}
	return email, role, err
}

// PendingInvites — выписанные, но ещё не принятые приглашения.
func (s *Store) PendingInvites(ctx context.Context) ([]StaffInvite, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, email, role, expires_at, created_at
		FROM staff_invites
		WHERE accepted_at IS NULL AND expires_at > now()
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	invites := []StaffInvite{}
	for rows.Next() {
		var i StaffInvite
		if err := rows.Scan(&i.ID, &i.Email, &i.Role, &i.ExpiresAt, &i.CreatedAt); err != nil {
			return nil, err
		}
		invites = append(invites, i)
	}
	return invites, rows.Err()
}

// RevokeInvite отзывает невыданную ссылку (передумали, ошиблись адресом).
func (s *Store) RevokeInvite(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM staff_invites WHERE id = $1 AND accepted_at IS NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ------------------------------------------------------------
// Список сотрудников, смена роли, увольнение
// ------------------------------------------------------------

type StaffMember struct {
	ID       int64     `json:"id"`
	Email    string    `json:"email"`
	Name     string    `json:"name"`
	Role     string    `json:"role"`
	IsActive bool      `json:"is_active"`
	JoinedAt time.Time `json:"joined_at"`
}

// StaffList — все сотрудники, включая уволенных: их видно с пометкой,
// потому что за ними остаётся история тикетов и складских движений.
func (s *Store) StaffList(ctx context.Context) ([]StaffMember, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, email, name, role, is_active, created_at
		FROM users WHERE role <> 'customer'
		ORDER BY is_active DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	staff := []StaffMember{}
	for rows.Next() {
		var m StaffMember
		if err := rows.Scan(&m.ID, &m.Email, &m.Name, &m.Role, &m.IsActive, &m.JoinedAt); err != nil {
			return nil, err
		}
		staff = append(staff, m)
	}
	return staff, rows.Err()
}

// UserIDByEmail — для консольных утилит: там человека знают по почте,
// а не по номеру в базе.
func (s *Store) UserIDByEmail(ctx context.Context, email string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// SetUserRole меняет роль. Роль 'customer' здесь тоже допустима —
// это «перевести обратно в покупатели», мягкая форма увольнения.
func (s *Store) SetUserRole(ctx context.Context, userID int64, role string) error {
	return s.updateUserGuardingAdmins(ctx, userID,
		`UPDATE users SET role = $2 WHERE id = $1`, role,
		role != RoleAdmin)
}

// SetUserActive увольняет и восстанавливает. При увольнении сразу
// удаляем сессии: иначе уволенный останется работать в панели
// с открытой вкладкой до истечения cookie — тридцать суток.
func (s *Store) SetUserActive(ctx context.Context, userID int64, active bool) error {
	if err := s.updateUserGuardingAdmins(ctx, userID,
		`UPDATE users SET is_active = $2 WHERE id = $1`, active,
		!active); err != nil {
		return err
	}
	if !active {
		_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
		return err
	}
	return nil
}

// updateUserGuardingAdmins выполняет UPDATE и, если операция уменьшает
// число админов, проверяет, что хотя бы один действующий админ остался.
// Проверка внутри транзакции — иначе два одновременных увольнения
// оба увидят «админов двое» и оба пройдут.
func (s *Store) updateUserGuardingAdmins(ctx context.Context, userID int64, query string, arg any, mayRemoveAdmin bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	res, err := tx.ExecContext(ctx, query, userID, arg)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	if mayRemoveAdmin {
		var admins int
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM users WHERE role = 'admin' AND is_active`).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return ErrLastAdmin
		}
	}
	return tx.Commit()
}
