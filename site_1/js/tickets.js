/* Тикеты поддержки в личном кабинете: список, создание, переписка. */
(function () {
  "use strict";

  var listEl = document.querySelector("[data-tickets]");
  var threadEl = document.querySelector("[data-ticket-thread]");
  var form = document.querySelector("[data-ticket-form]");
  if (!listEl || !form) return;

  var STATUS_RU = { open: "Открыт", in_progress: "В работе", resolved: "Решён", closed: "Закрыт" };

  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function date(iso) {
    return new Date(iso).toLocaleDateString("ru-RU");
  }
  function note(text, ok) {
    var el = form.querySelector(".form-note");
    el.textContent = text;
    el.classList.toggle("ok", !!ok);
    el.classList.toggle("err", !ok);
  }

  function loadList() {
    fetch("/api/me/tickets")
      .then(function (r) {
        if (!r.ok) throw new Error("HTTP " + r.status);
        return r.json();
      })
      .then(function (tickets) {
        if (!tickets.length) {
          listEl.innerHTML =
            '<p style="font-size:15px;margin:0;">Обращений пока нет. Если возник вопрос — напишите нам через форму ниже.</p>';
          return;
        }
        var rows = tickets.map(function (t) {
          return (
            "<tr><td>" + t.id + "</td><td>" + esc(t.subject) + "</td><td>" +
            (t.order_id ? "№" + t.order_id : "—") + "</td><td>" + date(t.updated_at) +
            '</td><td><span class="status-pill">' + (STATUS_RU[t.status] || esc(t.status)) +
            '</span></td><td><button class="btn btn--ghost" type="button" data-open-ticket="' +
            t.id + '">Открыть</button></td></tr>'
          );
        });
        listEl.innerHTML =
          '<table class="data-table">' +
          "<tr><th>№</th><th>Тема</th><th>Заказ</th><th>Обновлён</th><th>Статус</th><th></th></tr>" +
          rows.join("") +
          "</table>";
      })
      .catch(function () {
        listEl.innerHTML = '<p class="form-note err">Не удалось загрузить обращения.</p>';
      });
  }

  function loadThread(id) {
    fetch("/api/tickets/" + id)
      .then(function (r) {
        if (!r.ok) throw new Error("HTTP " + r.status);
        return r.json();
      })
      .then(function (data) {
        var t = data.ticket;
        var messages = data.messages.map(function (m) {
          return (
            '<div class="ticket-msg' + (m.from_support ? " ticket-msg--support" : "") + '">' +
            "<small>" + esc(m.author) + (m.from_support ? " · поддержка" : "") + " · " +
            date(m.created_at) + "</small>" + esc(m.body).replace(/\n/g, "<br />") + "</div>"
          );
        }).join("");
        /* «Решён» — это мнение поддержки, а не приговор: ответ клиента
           возвращает обращение в работу (см. store.AddTicketMessage).
           Говорим об этом прямо, иначе человек молча заведёт второе. */
        var resolvedHint = t.status === "resolved"
          ? '<p class="form-note">Мы считаем вопрос решённым. Если это не так — просто ответьте здесь, и обращение вернётся в работу.</p>'
          : "";
        var reply = t.status === "closed"
          ? '<p class="form-note">Тикет закрыт. Если вопрос остался — создайте новое обращение.</p>'
          : resolvedHint +
            '<form class="form-grid" data-reply-form data-ticket-id="' + t.id + '">' +
            '<textarea name="body" placeholder="Ваш ответ" required style="min-height:70px;"></textarea>' +
            '<div class="cart-actions"><button class="btn btn--primary" type="submit">Отправить</button>' +
            '<button class="btn btn--ghost" type="button" data-close-thread>Свернуть</button></div>' +
            "</form>";
        threadEl.innerHTML =
          '<div class="ticket-thread"><b>Тикет №' + t.id + " · " + esc(t.subject) + "</b>" +
          '<div style="margin-top:12px;">' + messages + "</div>" + reply + "</div>";
        threadEl.scrollIntoView({ behavior: "smooth", block: "nearest" });
      })
      .catch(function () {
        threadEl.innerHTML = '<p class="form-note err">Не удалось открыть тикет.</p>';
      });
  }

  document.addEventListener("click", function (e) {
    var open = e.target.closest("[data-open-ticket]");
    if (open) loadThread(open.getAttribute("data-open-ticket"));
    if (e.target.closest("[data-close-thread]")) threadEl.innerHTML = "";
  });

  /* Ответ в открытом тикете */
  threadEl.addEventListener("submit", function (e) {
    var replyForm = e.target.closest("[data-reply-form]");
    if (!replyForm) return;
    e.preventDefault();
    var id = replyForm.getAttribute("data-ticket-id");
    fetch("/api/tickets/" + id + "/messages", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ body: replyForm.elements.body.value.trim() })
    })
      .then(function (r) {
        if (!r.ok) throw new Error("HTTP " + r.status);
        loadThread(id);
        loadList(); /* updated_at поднимает тикет наверх */
      })
      .catch(function () {});
  });

  /* Новое обращение; в select — номера заказов пользователя */
  fetch("/api/me/orders")
    .then(function (r) { return r.ok ? r.json() : []; })
    .then(function (orders) {
      var select = form.elements.order_id;
      orders.forEach(function (o) {
        var opt = document.createElement("option");
        opt.value = o.id;
        opt.textContent = "Заказ №" + o.id + " от " + date(o.created_at);
        select.appendChild(opt);
      });
    })
    .catch(function () {});

  form.addEventListener("submit", function (e) {
    e.preventDefault();
    var body = {
      subject: form.elements.subject.value.trim(),
      message: form.elements.message.value.trim(),
      order_id: form.elements.order_id.value ? +form.elements.order_id.value : null
    };
    fetch("/api/tickets", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    })
      .then(function (r) {
        return r.json().then(function (data) { return { ok: r.ok, data: data }; });
      })
      .then(function (res) {
        if (!res.ok) {
          note(res.data.error || "Не получилось создать обращение.");
          return;
        }
        note("Обращение №" + res.data.id + " создано. Ответим на e-mail и здесь.", true);
        form.reset();
        loadList();
      })
      .catch(function () {
        note("Сервер недоступен. Попробуйте позже.");
      });
  });

  loadList();
})();
