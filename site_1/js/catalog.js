/* Каталог: карточки товаров рендерятся из GET /api/products,
   а не из хардкода в HTML. Цены приходят в копейках. */
(function () {
  "use strict";

  var root = document.querySelector("[data-products]");
  if (!root) return;

  /* Данные наши, но экранируем всегда: привычка дороже исключений. */
  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }

  function rub(kopecks) {
    return (kopecks / 100).toLocaleString("ru-RU") + " ₽";
  }

  /* Класс reveal сразу с visible: IntersectionObserver из main.js уже
     отработал и новые узлы наблюдать не будет. */
  function card(p) {
    return (
      '<article class="card reveal visible">' +
        '<div class="card-media ' + esc(p.slug) + '">' +
          '<img src="' + esc(p.image_path) + '" alt="' + esc(p.name) + '" />' +
          (p.badge ? '<span class="badge">' + esc(p.badge) + "</span>" : "") +
        "</div>" +
        '<div class="card-body">' +
          "<h3>" + esc(p.name) + "</h3>" +
          '<div class="card-tags">' +
            p.tags.map(function (t) { return '<span class="tag">' + esc(t) + "</span>"; }).join("") +
          "</div>" +
          '<p class="card-desc">' + esc(p.description) + "</p>" +
          '<div class="card-legal">' +
            "<b>Состав:</b> " + esc(p.composition) + "<br />" +
            "<b>Упаковка:</b> " + esc(p.package_info) + "<br />" +
            "<b>Хранение:</b> " + esc(p.storage_info) + "<br />" +
            "<b>Возврат:</b> 7 дней, дистанционно — согласно правилам." +
          "</div>" +
          '<div class="card-foot">' +
            '<div class="price">' + rub(p.price_kopecks) + " <small>/ уп.</small></div>" +
            '<button class="btn btn--primary" type="button" data-add' +
              ' data-id="' + esc(p.slug) + '"' +
              ' data-name="' + esc(p.name) + '"' +
              ' data-price="' + p.price_kopecks / 100 + '"' +
              ' data-img="' + esc(p.image_path) + '">В корзину</button>' +
          "</div>" +
        "</div>" +
      "</article>"
    );
  }

  fetch("/api/products")
    .then(function (r) {
      if (!r.ok) throw new Error("HTTP " + r.status);
      return r.json();
    })
    .then(function (products) {
      root.innerHTML = products.map(card).join("");
    })
    .catch(function () {
      root.innerHTML =
        '<p class="form-note err">Не удалось загрузить каталог. Обновите страницу.</p>';
    });
})();
