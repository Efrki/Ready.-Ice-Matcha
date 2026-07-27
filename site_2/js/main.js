/* Ready. Matcha Ice — прототип. Бэкенда нет: формы ничего не отправляют,
   корзина — демо на localStorage, оплата не подключена. */
(function () {
  "use strict";

  /* ---------- Мобильное меню ---------- */
  var burger = document.querySelector(".burger");
  var links = document.querySelector(".nav-pill");
  if (burger && links) {
    burger.addEventListener("click", function () {
      links.classList.toggle("open");
    });
  }

  /* ---------- Переключатель линейки: матча / кофе-матча ----------
     Цвета переключает CSS через html[data-line]. Здесь — фото, видео,
     слайдер сортов, состояние кнопок и запоминание выбора. Сам атрибут
     ставится инлайн-скриптом в <head>, чтобы страница не мигала зелёным.
     Слайдер и переключатель — один и тот же контрол: слайд = линейка. */
  var LINES = ["matcha", "coffee"];
  var LINE_KEY = "readyice2_line";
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
    var index = LINES.indexOf(line);
    if (index < 0) { line = "matcha"; index = 0; }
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

    /* Кросс-фейд слайдера сортов — тот же паттерн .active, что был до линейки */
    document.querySelectorAll(".slide-img").forEach(function (el, i) {
      el.classList.toggle("active", i === index);
    });
    document.querySelectorAll(".slide-info").forEach(function (el, i) {
      el.classList.toggle("active", i === index);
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

  function setLine(line) {
    try { localStorage.setItem(LINE_KEY, line); } catch (e) {}
    applyLine(line);
  }

  applyLine(getLine());

  document.querySelectorAll("[data-line-set]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      setLine(btn.getAttribute("data-line-set"));
    });
  });

  /* Стрелки слайдера просто перекидывают между двумя линейками */
  document.querySelectorAll("[data-prev], [data-next]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      setLine(getLine() === "matcha" ? "coffee" : "matcha");
    });
  });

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
    document.querySelectorAll(".gallery-item button").forEach(function (btn) {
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
  var CART_KEY = "readyice2_cart_v2";
  function getCart() {
    try { return JSON.parse(localStorage.getItem(CART_KEY)) || []; } catch (e) { return []; }
  }
  function saveCart(cart) {
    localStorage.setItem(CART_KEY, JSON.stringify(cart));
    renderBadge();
  }
  function renderBadge() {
    var count = getCart().reduce(function (s, i) { return s + i.qty; }, 0);
    document.querySelectorAll("[data-cart-count]").forEach(function (el) {
      el.textContent = count;
    });
  }
  renderBadge();

  document.querySelectorAll("[data-add]").forEach(function (btn) {
    btn.addEventListener("click", function () {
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
        '<p class="slide-name">Корзина пуста</p>' +
        '<p style="color:var(--muted);margin:0 0 24px;">Добавьте кубики матчи из каталога.</p>' +
        '<a class="btn btn--dark" href="catalog.html">Перейти в каталог</a>' +
        "</div>";
      return;
    }
    var total = 0;
    var rows = cart.map(function (i) {
      total += i.price * i.qty;
      return (
        '<div class="cart-row">' +
        (i.img ? '<img class="cart-thumb" src="' + i.img + '" alt="' + i.name + '" />' : "") +
        '<div class="cart-name"><b>' + i.name + "</b><br /><span class=\"label\">" + fmt(i.price) + " / уп.</span></div>" +
        '<div class="cart-qty">' +
        '<button type="button" data-dec="' + i.id + '" aria-label="Меньше">−</button>' +
        "<span>" + i.qty + "</span>" +
        '<button type="button" data-inc="' + i.id + '" aria-label="Больше">+</button>' +
        "</div>" +
        '<div class="cart-sum">' + fmt(i.price * i.qty) + "</div>" +
        '<button class="cart-remove" type="button" data-remove="' + i.id + '" aria-label="Удалить">×</button>' +
        "</div>"
      );
    }).join("");
    cartRoot.innerHTML =
      '<div class="cart-list">' + rows + "</div>" +
      '<div class="cart-total"><span class="label">Итого</span><span class="cart-total-sum">' + fmt(total) + "</span></div>" +
      '<label class="consent"><input type="checkbox" data-cart-consent />' +
      '<span>Я принимаю условия <a href="offer.html">публичной оферты</a> и <a href="returns.html">правил возврата</a>.</span></label>' +
      '<div class="cart-actions">' +
      '<button class="btn btn--dark" type="button" data-checkout>Оформить заказ</button>' +
      '<a class="btn" href="catalog.html">Продолжить покупки</a>' +
      "</div>" +
      '<div class="form-note" role="status" data-cart-note></div>';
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
      } else if (t.hasAttribute("data-checkout")) {
        var note = cartRoot.querySelector("[data-cart-note]");
        var consent = cartRoot.querySelector("[data-cart-consent]");
        if (!consent.checked) {
          note.textContent = "Отметьте согласие с офертой и правилами возврата.";
          note.classList.remove("ok");
          return;
        }
        saveCart([]);
        renderCartPage();
        var done = document.querySelector("[data-cart-done]");
        if (done) done.hidden = false;
      }
    });
  }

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
