package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"readyice/internal/store"
)

func (s *Server) handleCreateTicket(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, "Войдите, чтобы написать в поддержку.")
		return
	}

	var in struct {
		Subject string `json:"subject"`
		Message string `json:"message"`
		OrderID *int64 `json:"order_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Subject = strings.TrimSpace(in.Subject)
	in.Message = strings.TrimSpace(in.Message)
	if in.Subject == "" || in.Message == "" {
		jsonError(w, http.StatusBadRequest, "Заполните тему и текст обращения.")
		return
	}
	if in.OrderID != nil {
		ok, err := s.store.OrderBelongsTo(r.Context(), *in.OrderID, u.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		if !ok {
			jsonError(w, http.StatusBadRequest, "Такого заказа у вас нет.")
			return
		}
	}

	id, err := s.store.CreateTicket(r.Context(), u.ID, in.OrderID, in.Subject, in.Message)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (s *Server) handleMyTickets(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, "Вы не вошли в аккаунт.")
		return
	}
	tickets, err := s.store.TicketsByCustomer(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tickets)
}

func (s *Server) handleTicket(w http.ResponseWriter, r *http.Request) {
	u, ticketID, ok := s.ticketAccess(w, r)
	if !ok {
		return
	}
	// Внутренние заметки видит только поддержка. Клиенту они не приходят
	// даже в ответе API — их отсекает SQL.
	staff := store.Can(u.Role, store.SectionTickets)
	ticket, messages, err := s.store.TicketWithMessages(r.Context(), ticketID, staff)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": ticket, "messages": messages})
}

func (s *Server) handleAddTicketMessage(w http.ResponseWriter, r *http.Request) {
	u, ticketID, ok := s.ticketAccess(w, r)
	if !ok {
		return
	}

	var in struct {
		Body string `json:"body"`
		// Внутренняя заметка «для своих». Флаг от клиента ничего не решает:
		// не сотрудник не получит его в любом случае — см. ниже.
		Internal bool `json:"internal"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" {
		jsonError(w, http.StatusBadRequest, "Введите текст сообщения.")
		return
	}
	// Один и тот же признак решает две вещи: можно ли оставить
	// внутреннюю заметку и считается ли сообщение ответом клиента
	// (тогда решённое обращение вернётся в работу).
	staff := store.Can(u.Role, store.SectionTickets)
	internal := in.Internal && staff

	_, status, err := s.store.TicketMeta(r.Context(), ticketID)
	if err != nil {
		serverError(w, err)
		return
	}
	if status == "closed" {
		jsonError(w, http.StatusConflict, "Тикет закрыт — создайте новое обращение.")
		return
	}

	if err := s.store.AddTicketMessage(r.Context(), ticketID, u.ID, in.Body, internal, staff); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ticketAccess разбирает {id} из пути и проверяет права: тикет видят
// его владелец и сотрудники поддержки. Чужим — 404, а не 403: не
// раскрываем, что тикет с таким номером вообще существует.
func (s *Server) ticketAccess(w http.ResponseWriter, r *http.Request) (store.User, int64, bool) {
	u, err := s.currentUser(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, "Вы не вошли в аккаунт.")
		return store.User{}, 0, false
	}
	ticketID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		jsonError(w, http.StatusNotFound, "Тикет не найден.")
		return store.User{}, 0, false
	}
	owner, _, err := s.store.TicketMeta(r.Context(), ticketID)
	if errors.Is(err, store.ErrNotFound) {
		jsonError(w, http.StatusNotFound, "Тикет не найден.")
		return store.User{}, 0, false
	}
	if err != nil {
		serverError(w, err)
		return store.User{}, 0, false
	}
	if owner != u.ID && !store.Can(u.Role, store.SectionTickets) {
		jsonError(w, http.StatusNotFound, "Тикет не найден.")
		return store.User{}, 0, false
	}
	return u, ticketID, true
}
