/* Личный кабинет: профиль и история заказов из API.
   Без входа тут делать нечего — уводим на register.html. */
(function () {
  "use strict";

  var profileEl = document.querySelector("[data-profile]");
  var ordersEl = document.querySelector("[data-orders]");
  if (!profileEl || !ordersEl) return;

  var STATUS_RU = {
    new: "Новый",
    awaiting_payment: "Ждёт оплаты",
    paid: "Оплачен",
    packing: "Собираем",
    shipped: "В пути",
    delivered: "Доставлен",
    cancelled: "Отменён",
    refunded: "Возврат"
  };

  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function rub(kopecks) {
    return (kopecks / 100).toLocaleString("ru-RU") + " ₽";
  }

  fetch("/api/me")
    .then(function (r) {
      if (!r.ok) {
        window.location.replace("register.html");
        throw new Error("не авторизован");
      }
      return r.json();
    })
    .then(function (u) {
      profileEl.innerHTML =
        esc(u.name) + "<br />" + esc(u.email) + (u.phone ? "<br />" + esc(u.phone) : "");
      /* Ссылка на панель — только сотрудникам. Это косметика: доступ решает
         сервер, здесь мы лишь не показываем клиенту лишнюю кнопку. */
      var panelLink = document.querySelector("[data-panel-link]");
      if (panelLink && u.role && u.role !== "customer") panelLink.hidden = false;
      return fetch("/api/me/orders");
    })
    .then(function (r) {
      if (!r.ok) throw new Error("HTTP " + r.status);
      return r.json();
    })
    .then(function (orders) {
      if (!orders.length) {
        ordersEl.innerHTML =
          '<p style="font-size:15px;margin:0;">Заказов пока нет — <a href="catalog.html">выбрать набор</a>.</p>';
        return;
      }
      var rows = orders.map(function (o) {
        var items = o.items.map(function (i) { return esc(i.name) + " ×" + i.qty; }).join(" · ");
        var date = new Date(o.created_at).toLocaleDateString("ru-RU");
        return (
          "<tr><td>" + o.id + "</td><td>" + date + "</td><td>" + items + "</td><td>" +
          rub(o.total_kopecks) + '</td><td><span class="status-pill">' +
          (STATUS_RU[o.status] || esc(o.status)) + "</span></td></tr>"
        );
      });
      ordersEl.innerHTML =
        '<table class="data-table">' +
        "<tr><th>№</th><th>Дата</th><th>Состав</th><th>Сумма</th><th>Статус</th></tr>" +
        rows.join("") +
        "</table>";
    })
    .catch(function () {});

  document.querySelector("[data-logout]").addEventListener("click", function () {
    fetch("/api/logout", { method: "POST" })
      .then(function () { window.location.href = "index.html"; })
      .catch(function () { window.location.href = "index.html"; });
  });
})();
