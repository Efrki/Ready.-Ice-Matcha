package web

import (
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"readyice/internal/store"
)

const (
	sessionCookie = "session"
	sessionTTL    = 30 * 24 * time.Hour
)

// dummyHash — хэш, с которым мы сравниваем пароль, когда такого e-mail
// в базе нет.
//
// Зачем впустую жечь процессор: bcrypt намеренно медленный, около
// 60 мс. Без этой проверки ответ «нет такого адреса» приходил бы
// заметно быстрее, чем «пароль не подошёл», и по времени ответа можно
// было бы перебрать, какие адреса у нас зарегистрированы, — ровно то,
// от чего мы защищались, отдавая обоим случаям одинаковый текст.
//
// Считается один раз при старте: строка неважна, важна стоимость.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("сравнение впустую"), bcrypt.DefaultCost)

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.authLimiter.allow("register:" + clientIP(r)) {
		jsonError(w, http.StatusTooManyRequests, "Слишком много попыток. Подождите несколько минут.")
		return
	}
	var in struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Consent  bool   `json:"consent"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)

	switch {
	case in.Name == "":
		jsonError(w, http.StatusBadRequest, "Укажите имя.")
		return
	case !strings.Contains(in.Email, "@"):
		jsonError(w, http.StatusBadRequest, "Укажите корректный e-mail.")
		return
	case len(in.Password) < 8:
		jsonError(w, http.StatusBadRequest, "Пароль должен быть не короче 8 символов.")
		return
	case len(in.Password) > 72: // ограничение bcrypt
		jsonError(w, http.StatusBadRequest, "Пароль слишком длинный (максимум 72 символа).")
		return
	case !in.Consent:
		jsonError(w, http.StatusBadRequest, "Отметьте согласие на обработку персональных данных.")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		serverError(w, err)
		return
	}
	u, err := s.store.CreateUser(r.Context(), in.Email, string(hash), in.Name)
	if errors.Is(err, store.ErrEmailTaken) {
		jsonError(w, http.StatusConflict, "Такой e-mail уже зарегистрирован — попробуйте войти.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if !s.startSession(w, r, u.ID) {
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	// Ключевая защита от перебора пароля: считаем попытки по IP.
	if !s.authLimiter.allow("login:" + clientIP(r)) {
		jsonError(w, http.StatusTooManyRequests, "Слишком много попыток входа. Подождите несколько минут.")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}

	// Одинаковый ответ для «нет такого e-mail» и «пароль не подошёл»:
	// не подсказываем, какие адреса у нас зарегистрированы. Одинаковый
	// не только текст, но и время — см. dummyHash.
	const badLogin = "Неверный e-mail или пароль."

	u, hash, err := s.store.UserByEmail(r.Context(), strings.TrimSpace(in.Email))
	if errors.Is(err, store.ErrNotFound) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(in.Password)) //nolint:errcheck // ради времени, а не результата
		jsonError(w, http.StatusUnauthorized, badLogin)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		jsonError(w, http.StatusUnauthorized, badLogin)
		return
	}

	// Заодно прибираем просроченные сессии; ошибка тут не критична.
	_ = s.store.DeleteExpiredSessions(r.Context())

	if !s.startSession(w, r, u.ID) {
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.store.DeleteSession(r.Context(), c.Value); err != nil {
			serverError(w, err)
			return
		}
	}
	// MaxAge < 0 велит браузеру удалить cookie немедленно.
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, "Вы не вошли в аккаунт.")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// currentUser возвращает пользователя текущей сессии или store.ErrNotFound.
func (s *Server) currentUser(r *http.Request) (store.User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return store.User{}, store.ErrNotFound
	}
	return s.store.UserByToken(r.Context(), c.Value)
}

// startSession выпускает токен, сохраняет сессию в БД и ставит cookie.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) bool {
	token := rand.Text() // криптослучайный токен, 128+ бит энтропии
	expires := time.Now().Add(sessionTTL)
	if err := s.store.CreateSession(r.Context(), token, userID, expires); err != nil {
		serverError(w, err)
		return false
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,                 // cookie не виден из JS — защита от XSS
		SameSite: http.SameSiteLaxMode, // не уходит с чужих сайтов — защита от CSRF
		// Secure: true, — включить при переходе на HTTPS
	})
	return true
}
