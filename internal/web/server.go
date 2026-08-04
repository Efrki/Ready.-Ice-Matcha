// Пакет web — HTTP-слой: маршруты, JSON-хелперы, сессии в cookie.
package web

import (
	"embed"
	"net/http"
	"time"

	"readyice/internal/store"
)

// Панель сотрудника лежит внутри бинарника, а не в site_1.
//
// Это не про удобство: всё в site_1 раздаёт http.FileServer, который
// про роли ничего не знает. Положи мы панель туда — её HTML открыл бы
// любой, кто угадал адрес. Отсюда она уходит только через обработчик
// с проверкой роли.
//
//go:embed panel/*
var panelFS embed.FS

type Server struct {
	store *store.Store
	// Защита от перебора пароля и массовой регистрации: не больше
	// 10 попыток входа/регистрации с одного IP за 10 минут.
	authLimiter *rateLimiter
	// Оформление заказа доступно гостю, то есть кому угодно. Каждый
	// заказ списывает товар со склада — значит скриптом можно обнулить
	// остатки, не заплатив ни рубля. Двадцать заказов в час с адреса
	// живому покупателю хватит с запасом.
	orderLimiter *rateLimiter
}

// New собирает все маршруты приложения: API + статика сайта.
func New(st *store.Store, staticDir string) http.Handler {
	s := &Server{
		store:        st,
		authLimiter:  newRateLimiter(10, 10*time.Minute),
		orderLimiter: newRateLimiter(20, time.Hour),
	}
	mux := http.NewServeMux()

	// --- публичное и клиентское ---
	mux.HandleFunc("POST /api/register", s.handleRegister)
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/me", s.handleMe)
	mux.HandleFunc("GET /api/products", s.handleProducts)
	mux.HandleFunc("POST /api/orders", s.handleCreateOrder)
	mux.HandleFunc("GET /api/me/orders", s.handleMyOrders)
	mux.HandleFunc("GET /api/me/tickets", s.handleMyTickets)
	mux.HandleFunc("POST /api/tickets", s.handleCreateTicket)
	mux.HandleFunc("GET /api/tickets/{id}", s.handleTicket)
	mux.HandleFunc("POST /api/tickets/{id}/messages", s.handleAddTicketMessage)

	// Приём приглашения: доступен без входа — у человека ещё нет аккаунта.
	mux.HandleFunc("POST /api/invites/info", s.handleInviteInfo)
	mux.HandleFunc("POST /api/invites/accept", s.handleAcceptInvite)

	// --- панель сотрудника ---
	// Каждая ручка обёрнута requireSection: без нужной роли — 404.
	mux.HandleFunc("GET /api/staff/context", s.handleStaffContext)

	// Смотреть заказы может и поддержка, менять статус — только склад.
	mux.HandleFunc("GET /api/staff/orders",
		s.requireSection(store.SectionOrders, s.handleStaffOrders))
	mux.HandleFunc("GET /api/staff/orders/{id}",
		s.requireSection(store.SectionOrders, s.handleStaffOrder))
	mux.HandleFunc("POST /api/staff/orders/{id}/status",
		s.requireSection(store.PermOrderStatus, s.handleStaffOrderStatus))

	mux.HandleFunc("GET /api/staff/stock",
		s.requireSection(store.SectionStock, s.handleStaffStock))
	mux.HandleFunc("POST /api/staff/stock",
		s.requireSection(store.SectionStock, s.handleStaffStockAdjust))

	mux.HandleFunc("GET /api/staff/tickets",
		s.requireSection(store.SectionTickets, s.handleStaffTickets))
	mux.HandleFunc("POST /api/staff/tickets/{id}/assign",
		s.requireSection(store.SectionTickets, s.handleStaffTicketAssign))
	mux.HandleFunc("POST /api/staff/tickets/{id}/status",
		s.requireSection(store.SectionTickets, s.handleStaffTicketStatus))

	mux.HandleFunc("GET /api/staff/people",
		s.requireSection(store.SectionStaff, s.handleStaffPeople))
	mux.HandleFunc("POST /api/staff/invites",
		s.requireSection(store.SectionStaff, s.handleCreateInvite))
	mux.HandleFunc("POST /api/staff/invites/{id}/revoke",
		s.requireSection(store.SectionStaff, s.handleRevokeInvite))
	mux.HandleFunc("POST /api/staff/users/{id}/role",
		s.requireSection(store.SectionStaff, s.handleSetUserRole))
	mux.HandleFunc("POST /api/staff/users/{id}/active",
		s.requireSection(store.SectionStaff, s.handleSetUserActive))

	mux.HandleFunc("GET /panel", s.handlePanel)
	mux.HandleFunc("GET /panel/app.js", s.handlePanel)

	mux.Handle("/", http.FileServer(http.Dir(staticDir)))

	// Обёртки навешиваем на всё — и на API, и на статику. Порядок: лог
	// снаружи (видит итоговый ответ любого слоя), заголовки безопасности внутри.
	return requestLog(securityHeaders(mux))
}

// handlePanel отдаёт страницу панели и её скрипт — только сотрудникам.
// Посторонним 404: существование панели не наше дело им объяснять.
func (s *Server) handlePanel(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil || !store.IsStaff(u.Role) {
		http.NotFound(w, r)
		return
	}

	name, mime := "panel/index.html", "text/html; charset=utf-8"
	if r.URL.Path == "/panel/app.js" {
		name, mime = "panel/app.js", "text/javascript; charset=utf-8"
	}
	body, err := panelFS.ReadFile(name)
	if err != nil {
		serverError(w, err)
		return
	}
	// Панель меняется вместе с ролями и правами — кэшировать её нельзя.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", mime)
	w.Write(body) //nolint:errcheck // клиент отвалился — писать некуда
}
