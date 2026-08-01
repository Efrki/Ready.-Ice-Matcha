package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"readyice/internal/store"
)

// Тарифы доставки в копейках — как на странице «Доставка и оплата».
var deliveryPriceKopecks = map[string]int{
	"courier_msk_spb": 30000, // курьер по Москве и СПб
	"cdek_pickup":     35000, // СДЭК до пункта выдачи
	"cdek_courier":    50000, // курьер СДЭК до двери
}

// От этой суммы товаров доставка бесплатная.
const freeDeliveryFromKopecks = 250000

func (s *Server) handleMyOrders(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, "Вы не вошли в аккаунт.")
		return
	}
	orders, err := s.store.OrdersByCustomer(r.Context(), u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	// Заказ оформляет кто угодно, в том числе без аккаунта, и каждый
	// заказ снимает товар со склада. Лимит стоит до разбора тела:
	// отказывать надо раньше, чем мы начали делать работу.
	if !s.orderLimiter.allow("order:" + clientIP(r)) {
		jsonError(w, http.StatusTooManyRequests,
			"Слишком много заказов подряд. Подождите или позвоните нам.")
		return
	}
	var in struct {
		Items []struct {
			Slug string `json:"slug"`
			Qty  int    `json:"qty"`
		} `json:"items"`
		Name           string `json:"name"`
		Email          string `json:"email"`
		Phone          string `json:"phone"`
		DeliveryMethod string `json:"delivery_method"`
		City           string `json:"city"`
		Address        string `json:"address"`
		Postcode       string `json:"postcode"`
		Comment        string `json:"comment"`
		OfferAccepted  bool   `json:"offer_accepted"`
		// Ключ идемпотентности: браузер генерирует его один раз на корзину.
		// Повторная отправка того же ключа вернёт уже созданный заказ.
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	in.Phone = strings.TrimSpace(in.Phone)
	in.City = strings.TrimSpace(in.City)
	in.Address = strings.TrimSpace(in.Address)

	switch {
	case len(in.Items) == 0:
		jsonError(w, http.StatusBadRequest, "Корзина пуста.")
		return
	case in.Name == "" || in.Phone == "" || !strings.Contains(in.Email, "@"):
		jsonError(w, http.StatusBadRequest, "Заполните имя, e-mail и телефон.")
		return
	case in.City == "" || in.Address == "":
		jsonError(w, http.StatusBadRequest, "Укажите город и адрес доставки.")
		return
	case !in.OfferAccepted:
		jsonError(w, http.StatusBadRequest, "Подтвердите согласие с офертой и правилами возврата.")
		return
	}
	deliveryPrice, ok := deliveryPriceKopecks[in.DeliveryMethod]
	if !ok {
		jsonError(w, http.StatusBadRequest, "Выберите способ доставки.")
		return
	}

	// Одинаковые позиции складываем: {matcha×1, matcha×2} → matcha×3.
	qtyBySlug := map[string]int{}
	for _, it := range in.Items {
		if it.Qty < 1 || it.Qty > 99 {
			jsonError(w, http.StatusBadRequest, "Некорректное количество товара.")
			return
		}
		qtyBySlug[it.Slug] += it.Qty
	}

	// Цены берём только из БД — то, что прислал клиент, значения не имеет.
	products, err := s.store.Products(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	bySlug := map[string]store.Product{}
	for _, p := range products {
		bySlug[p.Slug] = p
	}

	var (
		items    []store.NewOrderItem
		subtotal int
	)
	for slug, qty := range qtyBySlug {
		p, ok := bySlug[slug]
		if !ok {
			jsonError(w, http.StatusBadRequest,
				fmt.Sprintf("Товара «%s» больше нет в каталоге — обновите корзину.", slug))
			return
		}
		items = append(items, store.NewOrderItem{
			ProductID:        p.ID,
			Name:             p.Name,
			UnitPriceKopecks: p.PriceKopecks,
			Qty:              qty,
		})
		subtotal += p.PriceKopecks * qty
	}

	delivery := deliveryPrice
	if subtotal >= freeDeliveryFromKopecks {
		delivery = 0
	}

	// Вошедшего привязываем к заказу; гость оформляет без аккаунта.
	var customerID *int64
	if u, err := s.currentUser(r); err == nil {
		customerID = &u.ID
	}

	// Ключ приходит от клиента, поэтому в базу его пускаем только в разумном
	// виде: это UUID, всё длиннее — попытка что-то сломать.
	key := strings.TrimSpace(in.IdempotencyKey)
	if len(key) > 64 {
		jsonError(w, http.StatusBadRequest, "Некорректный ключ запроса.")
		return
	}

	order, err := s.store.CreateOrder(r.Context(), store.NewOrder{
		CustomerID:      customerID,
		RecipientName:   in.Name,
		Email:           in.Email,
		Phone:           in.Phone,
		DeliveryMethod:  in.DeliveryMethod,
		City:            in.City,
		Address:         in.Address,
		Postcode:        strings.TrimSpace(in.Postcode),
		Comment:         strings.TrimSpace(in.Comment),
		SubtotalKopecks: subtotal,
		DeliveryKopecks: delivery,
		Items:           items,
		IdempotencyKey:  key,
	})
	if err != nil {
		// Товар кончился, пока покупатель заполнял форму. Это не сбой
		// сервера, а нормальная ситуация — отвечаем 409 и объясняем.
		if errors.Is(err, store.ErrOutOfStock) {
			jsonError(w, http.StatusConflict,
				"Товара не хватает на складе — уменьшите количество или уберите позицию из корзины.")
			return
		}
		serverError(w, err)
		return
	}

	// Повтор того же ключа — заказ уже есть, отвечаем 200, а не 201:
	// «ничего нового не создано».
	status := http.StatusCreated
	if order.Duplicate {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{
		"id":               order.ID,
		"subtotal_kopecks": order.SubtotalKopecks,
		"delivery_kopecks": order.DeliveryKopecks,
		"total_kopecks":    order.TotalKopecks,
	})
}
