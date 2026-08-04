/* Вход и регистрация: формы шлют JSON в API сервера.
   Ошибки показываются в .form-note, успех уводит в личный кабинет. */
(function () {
  "use strict";

  /* Уже вошёл? На этой странице делать нечего — сразу в кабинет. */
  fetch("/api/me")
    .then(function (r) { if (r.ok) window.location.replace("account.html"); })
    .catch(function () {});

  function showNote(form, text, ok) {
    var note = form.querySelector(".form-note");
    if (!note) return;
    note.textContent = text;
    note.classList.toggle("ok", !!ok);
    note.classList.toggle("err", !ok);
  }

  /* bind вешает на форму отправку JSON на url.
     buildBody собирает тело запроса; вернёт null — отправки не будет. */
  function bind(form, url, buildBody) {
    if (!form) return;
    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var body = buildBody(form);
      if (!body) return;
      var btn = form.querySelector('button[type="submit"]');
      btn.disabled = true;
      fetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body)
      })
        .then(function (r) {
          return r.json().then(function (data) { return { ok: r.ok, data: data }; });
        })
        .then(function (res) {
          if (res.ok) {
            showNote(form, "Готово! Переходим в личный кабинет…", true);
            window.location.href = "account.html";
          } else {
            showNote(form, res.data.error || "Что-то пошло не так. Попробуйте ещё раз.");
            btn.disabled = false;
          }
        })
        .catch(function () {
          showNote(form, "Сервер недоступен. Попробуйте позже.");
          btn.disabled = false;
        });
    });
  }

  bind(document.querySelector("[data-login]"), "/api/login", function (form) {
    return {
      email: form.elements.email.value.trim(),
      password: form.elements.password.value
    };
  });

  bind(document.querySelector("[data-register]"), "/api/register", function (form) {
    return {
      name: form.elements.name.value.trim(),
      email: form.elements.email.value.trim(),
      password: form.elements.password.value,
      consent: form.elements.consent.checked
    };
  });
})();
