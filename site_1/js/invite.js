/* Приём приглашения на работу.

   Токен берём из фрагмента ссылки (после «#») и дальше отправляем только
   в теле POST. Фрагмент браузер на сервер не шлёт вовсе, поэтому токен
   не попадает ни в логи сервера, ни в заголовок Referer при переходе
   по внешней ссылке. Это единственная причина такой конструкции. */
(function () {
  "use strict";

  var info = document.querySelector("[data-invite-info]");
  var form = document.querySelector("[data-invite-form]");
  if (!info || !form) return;

  var token = location.hash.slice(1);
  var ROLES = { support: "поддержка", warehouse: "склад", admin: "администратор" };

  function fail(text) {
    info.textContent = text;
    form.hidden = true;
  }

  if (!token) {
    fail("Ссылка неполная. Откройте её целиком — вместе с частью после решётки.");
    return;
  }

  function post(url, body) {
    return fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    }).then(function (r) {
      return r.json()
        .then(function (d) { return { ok: r.ok, data: d }; })
        .catch(function () { return { ok: r.ok, data: {} }; });
    });
  }

  post("/api/invites/info", { token: token })
    .then(function (res) {
      if (!res.ok) {
        fail("Ссылка недействительна или устарела. Попросите администратора выписать новую.");
        return;
      }
      /* textContent, а не innerHTML: e-mail приходит из базы. */
      info.textContent = "Вас приглашают в команду Ready. Matcha Ice — " +
        (ROLES[res.data.role] || res.data.role) + ". Учётная запись: " + res.data.email +
        ". Придумайте пароль, и всё.";
      form.hidden = false;
    })
    .catch(function () { fail("Сервер недоступен. Попробуйте позже."); });

  form.addEventListener("submit", function (e) {
    e.preventDefault();
    var note = form.querySelector(".form-note");
    var btn = form.querySelector('button[type="submit"]');
    btn.disabled = true;
    note.textContent = "";
    note.classList.remove("err");

    post("/api/invites/accept", {
      token: token,
      name: form.elements.name.value.trim(),
      password: form.elements.password.value
    }).then(function (res) {
      if (!res.ok) {
        note.textContent = res.data.error || "Не получилось. Попробуйте ещё раз.";
        note.classList.add("err");
        btn.disabled = false;
        return;
      }
      /* Сессия уже выдана — сразу в панель. */
      location.href = "/panel";
    }).catch(function () {
      note.textContent = "Сервер недоступен. Попробуйте позже.";
      note.classList.add("err");
      btn.disabled = false;
    });
  });
})();
