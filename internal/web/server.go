// Пакет web — HTTP-слой: маршруты, JSON-хелперы, сессии в cookie.
package web

import (
	"net/http"
	"time"

	"readyice/internal/store"
)

type Server struct {
	store *store.Store
	// Защита от перебора пароля и массовой регистрации: не больше
	// 10 попыток входа/регистрации с одного IP за 10 минут.
	authLimiter *rateLimiter
}

// New собирает все маршруты приложения: API + статика сайта.
func New(st *store.Store, staticDir string) http.Handler {
	s := &Server{
		store:       st,
		authLimiter: newRateLimiter(10, 10*time.Minute),
	}
	mux := http.NewServeMux()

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

	mux.Handle("/", http.FileServer(http.Dir(staticDir)))

	// Обёртки навешиваем на всё — и на API, и на статику. Порядок: лог
	// снаружи (видит итоговый ответ любого слоя), заголовки безопасности внутри.
	return requestLog(securityHeaders(mux))
}
