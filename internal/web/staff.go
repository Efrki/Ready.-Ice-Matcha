package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"readyice/internal/store"
)

// requireSection — единственная проверка прав на весь API панели.
//
// Оборачиваем каждый обработчик: до кода хендлера доходят только те,
// кому раздел разрешён таблицей ролей в store. Забыть проверку внутри
// хендлера невозможно — её там просто нет.
//
// grant — раздел («orders») либо точечное право («orders:status»):
// для проверки это одно и то же, разница только в том, рисует ли
// панель по нему вкладку.
func (s *Server) requireSection(grant string, next func(http.ResponseWriter, *http.Request, store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.currentUser(r)
		if err != nil {
			jsonError(w, http.StatusUnauthorized, "Вы не вошли в аккаунт.")
			return
		}
		if !store.Can(u.Role, grant) {
			// 404, а не 403: посторонний не должен узнать, что такой
			// раздел вообще существует.
			jsonError(w, http.StatusNotFound, "Страница не найдена.")
			return
		}
		next(w, r, u)
	}
}

// handleStaffContext отдаёт панели, кто вошёл и какие разделы ему рисовать.
func (s *Server) handleStaffContext(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, "Вы не вошли в аккаунт.")
		return
	}
	// Покупателю здесь ответить нечем — у него нет ни одного права.
	// Отдаём 404, как и все ручки панели: посторонний не должен по ответу
	// понять, что за этим адресом что-то есть.
	if !store.IsStaff(u.Role) {
		jsonError(w, http.StatusNotFound, "Страница не найдена.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":     u,
		"sections": store.Sections(u.Role), // вкладки меню
		"grants":   store.Grants(u.Role),   // по ним панель решает, какие кнопки рисовать
	})
}

// ------------------------------------------------------------
// Заказы
// ------------------------------------------------------------

func (s *Server) handleStaffOrders(w http.ResponseWriter, r *http.Request, _ store.User) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	orders, err := s.store.StaffOrders(r.Context(), r.URL.Query().Get("status"), q)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

// handleStaffOrder — один заказ по номеру. Отдельно от ленты, потому что
// открывается из карточки обращения, где номер уже известен.
func (s *Server) handleStaffOrder(w http.ResponseWriter, r *http.Request, _ store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	order, err := s.store.StaffOrderByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		jsonError(w, http.StatusNotFound, "Заказ не найден.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (s *Server) handleStaffOrderStatus(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		To   string `json:"to"`
		Note string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}

	err := s.store.SetOrderStatus(r.Context(), id, in.To,
		store.Actor{Kind: store.ActorStaff, ID: &u.ID}, strings.TrimSpace(in.Note))
	switch {
	case errors.Is(err, store.ErrNotFound):
		jsonError(w, http.StatusNotFound, "Заказ не найден.")
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		var bad store.ErrBadTransition
		if errors.As(err, &bad) {
			jsonError(w, http.StatusConflict, bad.Error())
			return
		}
		serverError(w, err)
	}
}

// ------------------------------------------------------------
// Склад
// ------------------------------------------------------------

func (s *Server) handleStaffStock(w http.ResponseWriter, r *http.Request, _ store.User) {
	levels, err := s.store.StockLevels(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, levels)
}

// handleStaffStockAdjust — веб-версия того же, что умеет cmd/stockctl.
// Оба интерфейса зовут одни и те же функции store: логика склада
// описана один раз.
func (s *Server) handleStaffStockAdjust(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Slug   string `json:"slug"`
		Reason string `json:"reason"`
		Qty    int    `json:"qty"` // для recount — фактический остаток
		Doc    string `json:"doc"`
		Note   string `json:"note"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Slug = strings.TrimSpace(in.Slug)
	if in.Slug == "" || in.Qty < 0 {
		jsonError(w, http.StatusBadRequest, "Укажите товар и количество.")
		return
	}

	var (
		left int
		err  error
	)
	switch in.Reason {
	case store.ReasonRecount:
		left, err = s.store.RecountStock(r.Context(), in.Slug, in.Qty,
			strings.TrimSpace(in.Note), &u.ID)
	case store.ReasonReceipt, store.ReasonWriteoff:
		if in.Qty == 0 {
			jsonError(w, http.StatusBadRequest, "Количество не может быть нулевым.")
			return
		}
		delta := in.Qty
		if in.Reason == store.ReasonWriteoff {
			delta = -delta
		}
		left, err = s.store.AdjustStock(r.Context(), store.StockChange{
			Slug:       in.Slug,
			Delta:      delta,
			Reason:     in.Reason,
			Source:     store.SourceManual,
			ExternalID: strings.TrimSpace(in.Doc),
			Note:       strings.TrimSpace(in.Note),
			ActorID:    &u.ID,
		})
	default:
		jsonError(w, http.StatusBadRequest, "Неизвестная операция со складом.")
		return
	}

	switch {
	case errors.Is(err, store.ErrNotFound):
		jsonError(w, http.StatusNotFound, "Такого товара нет в каталоге.")
	case errors.Is(err, store.ErrDuplicateMovement):
		jsonError(w, http.StatusConflict, "Документ с таким номером уже проведён — остаток не изменён.")
	case errors.Is(err, store.ErrOutOfStock):
		jsonError(w, http.StatusConflict, "Нельзя списать больше, чем лежит на складе.")
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]int{"stock": left})
	}
}

// ------------------------------------------------------------
// Обращения
// ------------------------------------------------------------

func (s *Server) handleStaffTickets(w http.ResponseWriter, r *http.Request, u store.User) {
	queue := r.URL.Query().Get("queue")
	if queue == "" {
		queue = store.QueueFree
	}
	tickets, err := s.store.StaffTickets(r.Context(), queue, u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tickets)
}

func (s *Server) handleStaffTicketAssign(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Mine bool `json:"mine"` // true — взять себе, false — вернуть в общую очередь
	}
	if !readJSON(w, r, &in) {
		return
	}
	var assignee *int64
	if in.Mine {
		assignee = &u.ID
	}
	if err := s.store.AssignTicket(r.Context(), id, assignee); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			jsonError(w, http.StatusNotFound, "Обращение не найдено.")
			return
		}
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStaffTicketStatus(w http.ResponseWriter, r *http.Request, _ store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !store.IsTicketStatus(in.Status) {
		jsonError(w, http.StatusBadRequest, "Неизвестный статус обращения.")
		return
	}
	if err := s.store.SetTicketStatus(r.Context(), id, in.Status); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			jsonError(w, http.StatusNotFound, "Обращение не найдено.")
			return
		}
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ------------------------------------------------------------
// Сотрудники: найм и увольнение
// ------------------------------------------------------------

func (s *Server) handleStaffPeople(w http.ResponseWriter, r *http.Request, _ store.User) {
	people, err := s.store.StaffList(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	invites, err := s.store.PendingInvites(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"staff":   people,
		"invites": invites,
		"roles":   store.StaffRoles,
	})
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Email = strings.TrimSpace(in.Email)
	if !strings.Contains(in.Email, "@") {
		jsonError(w, http.StatusBadRequest, "Укажите корректный e-mail.")
		return
	}
	if !store.IsAssignableRole(in.Role) {
		jsonError(w, http.StatusBadRequest, "Выберите роль.")
		return
	}

	token, err := s.store.CreateStaffInvite(r.Context(), in.Email, in.Role, u.ID)
	if errors.Is(err, store.ErrEmailTaken) {
		jsonError(w, http.StatusConflict,
			"У этого адреса уже есть аккаунт — измените ему роль в списке сотрудников.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	// Письмо со ссылкой уже поставлено в очередь внутри CreateStaffInvite.
	// Ссылку всё равно показываем админу: пока почтовые доступы не прописаны,
	// письмо уходит в лог сервера, и передать её можно руками. Даже с
	// настроенной почтой это полезно — письма теряются и попадают в спам.
	writeJSON(w, http.StatusCreated, map[string]string{
		"invite_url": inviteURL(r, token),
	})
}

func (s *Server) handleRevokeInvite(w http.ResponseWriter, r *http.Request, _ store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.RevokeInvite(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			jsonError(w, http.StatusNotFound, "Приглашение не найдено.")
			return
		}
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetUserRole(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Role != store.RoleCustomer && !store.IsAssignableRole(in.Role) {
		jsonError(w, http.StatusBadRequest, "Неизвестная роль.")
		return
	}
	if id == u.ID {
		jsonError(w, http.StatusConflict, "Свою роль изменить нельзя — попросите другого администратора.")
		return
	}
	s.finishStaffUpdate(w, s.store.SetUserRole(r.Context(), id, in.Role))
}

func (s *Server) handleSetUserActive(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		IsActive bool `json:"is_active"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if id == u.ID {
		jsonError(w, http.StatusConflict, "Уволить самого себя нельзя.")
		return
	}
	s.finishStaffUpdate(w, s.store.SetUserActive(r.Context(), id, in.IsActive))
}

func (s *Server) finishStaffUpdate(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		jsonError(w, http.StatusNotFound, "Сотрудник не найден.")
	case errors.Is(err, store.ErrLastAdmin):
		jsonError(w, http.StatusConflict,
			"Это последний администратор — сначала назначьте другого, иначе в панель никто не войдёт.")
	case err != nil:
		serverError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// ------------------------------------------------------------
// Приём приглашения — единственные публичные ручки этого файла
// ------------------------------------------------------------

// Токен приглашения ходит только в теле POST и во фрагменте ссылки
// (после «#»). В адрес запроса его класть нельзя: путь попадает
// в наш же лог запросов, в историю браузера и в заголовок Referer.
func (s *Server) handleInviteInfo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	email, role, err := s.store.InviteEmail(r.Context(), in.Token)
	if err != nil {
		jsonError(w, http.StatusNotFound, "Ссылка недействительна или устарела.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"email": email, "role": role})
}

func (s *Server) handleAcceptInvite(w http.ResponseWriter, r *http.Request) {
	// Ссылку можно подбирать так же, как пароль, — поэтому тот же лимит.
	if !s.authLimiter.allow("invite:" + clientIP(r)) {
		jsonError(w, http.StatusTooManyRequests, "Слишком много попыток. Подождите несколько минут.")
		return
	}
	var in struct {
		Token    string `json:"token"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "":
		jsonError(w, http.StatusBadRequest, "Укажите имя.")
		return
	case len(in.Password) < 8:
		jsonError(w, http.StatusBadRequest, "Пароль должен быть не короче 8 символов.")
		return
	case len(in.Password) > 72: // ограничение bcrypt
		jsonError(w, http.StatusBadRequest, "Пароль слишком длинный (максимум 72 символа).")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		serverError(w, err)
		return
	}
	u, err := s.store.AcceptStaffInvite(r.Context(), in.Token, in.Name, string(hash))
	switch {
	case errors.Is(err, store.ErrInviteExpired):
		jsonError(w, http.StatusNotFound, "Ссылка недействительна или устарела — попросите новую.")
		return
	case errors.Is(err, store.ErrEmailTaken):
		jsonError(w, http.StatusConflict, "На этот адрес уже есть аккаунт.")
		return
	case err != nil:
		serverError(w, err)
		return
	}

	if !s.startSession(w, r, u.ID) {
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// ------------------------------------------------------------
// Мелочи
// ------------------------------------------------------------

// pathID разбирает {id} из адреса.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		jsonError(w, http.StatusNotFound, "Не найдено.")
		return 0, false
	}
	return id, true
}

// inviteURL собирает ссылку приглашения. Схему берём по факту наличия
// TLS: за прокси об этом скажет заголовок, но доверять ему можно будет
// только после настройки самого прокси (см. PLAN.md).
func inviteURL(r *http.Request, token string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/invite.html#" + token
}
