// Пакет web — HTTP-слой: маршруты, JSON-хелперы, сессии в cookie.
package web

import (
	"net/http"

	"readyice/internal/store"
)

type Server struct {
	store *store.Store
}

// New собирает все маршруты приложения: API + статика сайта.
func New(st *store.Store, staticDir string) http.Handler {
	s := &Server{store: st}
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
	return mux
}
