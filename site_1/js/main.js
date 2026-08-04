/* Ready. Matcha Ice — прототип. Бэкенда нет: формы ничего не отправляют,
   корзина — демо на localStorage, оплата не подключена. */
(function () {
  "use strict";

  /* ---------- Мобильное меню ---------- */
  var burger = document.querySelector(".burger");
  var links = document.querySelector(".nav-links");
  if (burger && links) {
    burger.addEventListener("click", function () {
      links.classList.toggle("open");
    });
  }

  /* ---------- Переключатель линейки: матча / кофе-матча ----------
     Цвета переключает CSS через html[data-line]. Здесь — только фото,
     видео, состояние кнопок и запоминание выбора. Сам атрибут ставится
     инлайн-скриптом в <head>, чтобы страница не мигала зелёным. */
  var LINE_KEY = "readyice1_line";
  var reduceMotion =
    window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  function getLine() {
    try {
      return localStorage.getItem(LINE_KEY) === "coffee" ? "coffee" : "matcha";
    } catch (e) {
      return "matcha";
    }
  }

  function applyLine(line) {
    document.documentElement.setAttribute("data-line", line);

    document.querySelectorAll("[data-line-img]").forEach(function (img) {
      var src = img.getAttribute("data-src-" + line);
      var alt = img.getAttribute("data-alt-" + line);
      if (src) img.setAttribute("src", src);
      if (alt) img.setAttribute("alt", alt);
    });

    document.querySelectorAll("[data-line-set]").forEach(function (btn) {
      btn.setAttribute("aria-pressed", btn.getAttribute("data-line-set") === line ? "true" : "false");
    });

    document.querySelectorAll("[data-line-video]").forEach(function (video) {
      var poster = video.getAttribute("data-poster-" + line);
      if (poster) video.setAttribute("poster", poster);
      /* При reduced motion видео не грузим вообще — остаётся статичный постер. */
      if (reduceMotion) return;
      /* Если ролика для линейки нет, откатываемся на матчу; если нет и его —
         остаётся постер, консоль чистая. */
      var src = video.getAttribute("data-src-" + line) || video.getAttribute("data-src-matcha");
      if (!src || video.getAttribute("src") === src) return;
      video.setAttribute("src", src);
      var playing = video.play();
      if (playing && playing.catch) playing.catch(function () {});
    });
  }

  applyLine(getLine());

  document.querySelectorAll("[data-line-set]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var line = btn.getAttribute("data-line-set");
      try { localStorage.setItem(LINE_KEY, line); } catch (e) {}
      applyLine(line);
    });
  });

  /* ---------- Шапка: «Войти» превращается в имя вошедшего ---------- */
  fetch("/api/me")
    .then(function (r) { return r.ok ? r.json() : null; })
    .then(function (user) {
      if (!user) return;
      document.querySelectorAll('.nav-actions a[href="register.html"]').forEach(function (a) {
        a.textContent = user.name;
        a.setAttribute("href", "account.html");
        a.setAttribute("title", "Личный кабинет");
      });
    })
    .catch(function () {}); /* открыто как file:// или сервер лёг — остаётся «Войти» */

  /* ---------- Демо-формы ---------- */
  document.querySelectorAll("form[data-demo]").forEach(function (form) {
    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var note = form.querySelector(".form-note");
      var consent = form.querySelector('input[type="checkbox"][required]');
      if (consent && !consent.checked) {
        if (note) {
          note.textContent = "Отметьте согласие на обработку персональных данных.";
          note.classList.remove("ok");
        }
        return;
      }
      if (note) {
        note.textContent =
          "Спасибо! Это демонстрационная форма — данные никуда не отправляются.";
        note.classList.add("ok");
      }
      form.reset();
    });
  });

  /* ---------- Scroll-reveal ---------- */
  var revealEls = document.querySelectorAll(".reveal");
  if ("IntersectionObserver" in window && revealEls.length) {
    var io = new IntersectionObserver(
      function (entries) {
        entries.forEach(function (entry) {
          if (entry.isIntersecting) {
            entry.target.classList.add("visible");
            io.unobserve(entry.target);
          }
        });
      },
      { threshold: 0.15 }
    );
    revealEls.forEach(function (el) { io.observe(el); });
  } else {
    revealEls.forEach(function (el) { el.classList.add("visible"); });
  }

  /* ---------- Лайтбокс галереи ---------- */
  var lightbox = document.querySelector(".lightbox");
  if (lightbox) {
    var lbImg = lightbox.querySelector("img");
    var lbOpen = function (src, alt) {
      lbImg.src = src;
      lbImg.alt = alt || "";
      lightbox.hidden = false;
      document.body.style.overflow = "hidden";
    };
    var lbClose = function () {
      lightbox.hidden = true;
      lbImg.src = "";
      document.body.style.overflow = "";
    };
    document.querySelectorAll(".gallery-item").forEach(function (btn) {
      btn.addEventListener("click", function () {
        var img = btn.querySelector("img");
        lbOpen(img.src, img.alt);
      });
    });
    lightbox.addEventListener("click", function (e) {
      if (e.target !== lbImg) lbClose();
    });
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && !lightbox.hidden) lbClose();
    });
  }

  /* ---------- Корзина (демо, localStorage) ---------- */
  /* v2 — линейка сменилась с трёх зелёных SKU на «Матча / Кофе-матча»;
     старые корзины с classic/premium/latte просто игнорируются. */
  var CART_KEY = "readyice1_cart_v2";
  function getCart() {
    try { return JSON.parse(localStorage.getItem(CART_KEY)) || []; } catch (e) { return []; }
  }
  /* Корзина лежит в localStorage, то есть её содержимое — не наши данные,
     а то, что лежит в браузере посетителя. Подставлять это в HTML без
     экранирования нельзя, даже если положили туда мы сами: так же
     экранирует каталог и личный кабинет. */
  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function saveCart(cart) {
    localStorage.setItem(CART_KEY, JSON.stringify(cart));
    renderBadge();
    /* js/cart.js слушает это событие и пересчитывает доставку и итог */
    document.dispatchEvent(new Event("cart:changed"));
  }
  function renderBadge() {
    var count = getCart().reduce(function (s, i) { return s + i.qty; }, 0);
    document.querySelectorAll("[data-cart-count]").forEach(function (el) {
      el.textContent = count;
    });
  }
  renderBadge();

  /* Делегирование на документ: карточки каталога рендерятся из API уже
     после загрузки страницы, слушать сами кнопки было бы поздно. */
  document.addEventListener("click", function (e) {
    var btn = e.target.closest("[data-add]");
    if (!btn) return;
    var cart = getCart();
    var id = btn.getAttribute("data-id");
    var item = null;
    for (var i = 0; i < cart.length; i++) if (cart[i].id === id) item = cart[i];
    if (item) item.qty += 1;
    else cart.push({
      id: id,
      name: btn.getAttribute("data-name"),
      price: +btn.getAttribute("data-price"),
      img: btn.getAttribute("data-img") || "",
      qty: 1
    });
    saveCart(cart);
    var old = btn.textContent;
    btn.textContent = "Добавлено ✓";
    btn.disabled = true;
    setTimeout(function () { btn.textContent = old; btn.disabled = false; }, 1100);
  });

  /* Страница корзины */
  var cartRoot = document.querySelector("[data-cart-root]");
  function fmt(n) { return n.toLocaleString("ru-RU") + " ₽"; }
  function renderCartPage() {
    if (!cartRoot) return;
    var cart = getCart();
    if (!cart.length) {
      cartRoot.innerHTML =
        '<div class="cart-empty">' +
        "<h3>Корзина пуста</h3>" +
        '<p style="color:rgba(20,51,31,0.7);margin:0 0 24px;">Добавьте кубики матчи из каталога.</p>' +
        '<a class="btn btn--primary" href="catalog.html">Перейти в каталог</a>' +
        "</div>";
      return;
    }
    var total = 0;
    var rows = cart.map(function (i) {
      /* Числа из localStorage тоже приводим: испорченная запись должна
         дать 0, а не «NaN ₽» во всей корзине. Итог всё равно считает
         сервер по своему каталогу. */
      i.price = +i.price || 0;
      i.qty = +i.qty || 0;
      total += i.price * i.qty;
      return (
        '<div class="cart-row">' +
        (i.img ? '<img class="cart-thumb" src="' + esc(i.img) + '" alt="' + esc(i.name) + '" />' : "") +
        '<div class="cart-name"><b>' + esc(i.name) + "</b><br /><small>" + fmt(i.price) + " / уп.</small></div>" +
        '<div class="cart-qty">' +
        '<button type="button" data-dec="' + esc(i.id) + '" aria-label="Меньше">−</button>' +
        "<span>" + (+i.qty || 0) + "</span>" +
        '<button type="button" data-inc="' + esc(i.id) + '" aria-label="Больше">+</button>' +
        "</div>" +
        '<div class="cart-sum">' + fmt(i.price * i.qty) + "</div>" +
        '<button class="cart-remove" type="button" data-remove="' + esc(i.id) + '" aria-label="Удалить">×</button>' +
        "</div>"
      );
    }).join("");
    /* Оформление (контакты, доставка, оферта) — в форме [data-checkout-form]
       на cart.html, ею управляет js/cart.js. Здесь только список. */
    cartRoot.innerHTML =
      '<div class="cart-list">' + rows + "</div>" +
      '<div class="cart-total"><span>Товары</span><span class="cart-total-sum">' + fmt(total) + "</span></div>";
  }
  if (cartRoot) {
    renderCartPage();
    cartRoot.addEventListener("click", function (e) {
      var t = e.target;
      var cart = getCart();
      var find = function (id) {
        for (var i = 0; i < cart.length; i++) if (cart[i].id === id) return cart[i];
        return null;
      };
      if (t.hasAttribute("data-inc")) {
        find(t.getAttribute("data-inc")).qty += 1;
        saveCart(cart); renderCartPage();
      } else if (t.hasAttribute("data-dec")) {
        var it = find(t.getAttribute("data-dec"));
        it.qty -= 1;
        if (it.qty <= 0) cart = cart.filter(function (i) { return i.id !== it.id; });
        saveCart(cart); renderCartPage();
      } else if (t.hasAttribute("data-remove")) {
        cart = cart.filter(function (i) { return i.id !== t.getAttribute("data-remove"); });
        saveCart(cart); renderCartPage();
      }
    });
  }

  /* Маленький мостик для js/cart.js: очистить корзину и перерисовать
     страницу после успешного оформления заказа. */
  window.readyCart = { save: saveCart, renderPage: renderCartPage };

  /* ---------- Cookie-баннер ---------- */
  var cookie = document.querySelector(".cookie");
  if (cookie) {
    if (localStorage.getItem("readyice_cookie") === "done") {
      cookie.classList.add("hidden");
    }
    cookie.querySelectorAll("[data-cookie]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        localStorage.setItem("readyice_cookie", "done");
        cookie.classList.add("hidden");
      });
    });
  }
})();
