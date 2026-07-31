/* Оформление заказа: форма на cart.html шлёт POST /api/orders.
   Сервер сам пересчитывает цены по БД; здесь суммы — только для показа. */
(function () {
  "use strict";

  var form = document.querySelector("[data-checkout-form]");
  if (!form) return;

  var CART_KEY = "readyice1_cart_v2";
  var ORDER_KEY = "readyice1_order_key";

  /* Ключ идемпотентности: один на текущую корзину. Пока заказ не создан,
     ключ лежит в localStorage — повторная отправка (дважды нажали кнопку,
     отвалилась сеть и человек нажал ещё раз) придёт с тем же ключом,
     и сервер вернёт уже созданный заказ вместо второго такого же. */
  function orderKey() {
    var k = localStorage.getItem(ORDER_KEY);
    if (!k) {
      k = (window.crypto && crypto.randomUUID)
        ? crypto.randomUUID()
        : String(Date.now()) + "-" + Math.random().toString(16).slice(2);
      localStorage.setItem(ORDER_KEY, k);
    }
    return k;
  }
  /* Для показа до ответа сервера; настоящий расчёт делает сервер. */
  var DELIVERY_RUB = { courier_msk_spb: 300, cdek_pickup: 350, cdek_courier: 500 };
  var FREE_FROM_RUB = 2500;

  function getCart() {
    try { return JSON.parse(localStorage.getItem(CART_KEY)) || []; } catch (e) { return []; }
  }
  function fmt(n) { return n.toLocaleString("ru-RU") + " ₽"; }

  /* Показ/скрытие формы и пересчёт «Доставка» + «Итого» */
  function update() {
    var cart = getCart();
    form.hidden = !cart.length;
    if (!cart.length) return;
    var subtotal = cart.reduce(function (s, i) { return s + i.price * i.qty; }, 0);
    var delivery = subtotal >= FREE_FROM_RUB ? 0 : DELIVERY_RUB[form.elements.delivery_method.value];
    form.querySelector("[data-delivery-sum]").textContent = delivery ? fmt(delivery) : "бесплатно";
    form.querySelector("[data-grand-total]").textContent = fmt(subtotal + delivery);
  }

  document.addEventListener("cart:changed", update);
  form.elements.delivery_method.addEventListener("change", update);
  update();

  /* Вошёл в аккаунт — контакты уже известны, заполняем пустые поля */
  fetch("/api/me")
    .then(function (r) { return r.ok ? r.json() : null; })
    .then(function (u) {
      if (!u) return;
      if (!form.elements.name.value) form.elements.name.value = u.name;
      if (!form.elements.email.value) form.elements.email.value = u.email;
      if (!form.elements.phone.value && u.phone) form.elements.phone.value = u.phone;
    })
    .catch(function () {});

  form.addEventListener("submit", function (e) {
    e.preventDefault();
    var note = form.querySelector("[data-order-note]");
    var btn = form.querySelector('button[type="submit"]');

    var body = {
      items: getCart().map(function (i) { return { slug: i.id, qty: i.qty }; }),
      name: form.elements.name.value.trim(),
      email: form.elements.email.value.trim(),
      phone: form.elements.phone.value.trim(),
      delivery_method: form.elements.delivery_method.value,
      city: form.elements.city.value.trim(),
      address: form.elements.address.value.trim(),
      postcode: form.elements.postcode.value.trim(),
      comment: form.elements.comment.value.trim(),
      offer_accepted: form.elements.offer.checked,
      idempotency_key: orderKey()
    };

    btn.disabled = true;
    fetch("/api/orders", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    })
      .then(function (r) {
        return r.json().then(function (data) { return { ok: r.ok, data: data }; });
      })
      .then(function (res) {
        if (!res.ok) {
          note.textContent = res.data.error || "Не получилось оформить заказ. Попробуйте ещё раз.";
          note.classList.add("err");
          btn.disabled = false;
          return;
        }
        /* Успех: корзину чистим, ключ отпускаем — следующий заказ будет новым */
        localStorage.removeItem(ORDER_KEY);
        window.readyCart.save([]);
        window.readyCart.renderPage();
        var done = document.querySelector("[data-cart-done]");
        done.innerHTML =
          "<b>Заказ №" + res.data.id + " оформлен!</b> Сумма к оплате при получении — " +
          fmt(res.data.total_kopecks / 100) +
          ". Подтверждение придёт на e-mail, статус заказа — в личном кабинете.";
        done.hidden = false;
        window.scrollTo({ top: 0, behavior: "smooth" });
      })
      .catch(function () {
        note.textContent = "Сервер недоступен. Попробуйте позже.";
        note.classList.add("err");
        btn.disabled = false;
      });
  });
})();
