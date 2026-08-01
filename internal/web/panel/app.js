/* Панель сотрудника. Одна страница, разделы включаются по роли —
   какие именно, решает сервер (store.Sections), фронтенд лишь рисует
   присланный список. Прав здесь не проверяют: любую ручку API защищает
   requireSection на сервере, а меню — это удобство, а не защита.

   Весь DOM собирается функцией h() через textContent. Никакого innerHTML
   с данными из базы: имя клиента или текст обращения вполне может
   содержать «<script>», и его нужно показать как текст. */
(function () {
  "use strict";

  var view = document.querySelector("[data-view]");
  var nav = document.querySelector("[data-nav]");
  var ctx = null;    // {user, sections, grants}
  var current = null;

  /* Что раздел показывал в прошлый раз. Нужно, чтобы после действия
     (смены статуса, взятия тикета) перерисовка возвращала человека
     туда же, где он был, а не сбрасывала поиск и фильтры. */
  var state = {
    orders: { status: "", query: "" },
    tickets: { queue: "free" }
  };

  /* ---------- мелкие помощники ---------- */

  function h(tag, opts) {
    var el = document.createElement(tag);
    opts = opts || {};
    if (opts.text != null) el.textContent = String(opts.text);
    if (opts.cls) el.className = opts.cls;
    if (opts.attrs) Object.keys(opts.attrs).forEach(function (k) {
      el.setAttribute(k, opts.attrs[k]);
    });
    if (opts.on) Object.keys(opts.on).forEach(function (k) {
      el.addEventListener(k, opts.on[k]);
    });
    for (var i = 2; i < arguments.length; i++) {
      var c = arguments[i];
      if (c == null || c === false) continue;
      el.appendChild(typeof c === "string" ? document.createTextNode(c) : c);
    }
    return el;
  }

  /* fill — то же, что replaceChildren, но выбрасывает null и false.
     Родной replaceChildren пропущенный null не игнорирует, а превращает
     в текстовый узел «null» — именно так на странице появлялась эта
     надпись. Поэтому меняем детей только через fill. */
  function fill(el) {
    var kids = [];
    for (var i = 1; i < arguments.length; i++) {
      var c = arguments[i];
      if (c == null || c === false) continue;
      kids.push(c);
    }
    el.replaceChildren.apply(el, kids);
  }

  function api(method, url, body) {
    var init = { method: method, headers: {} };
    if (body !== undefined) {
      init.headers["Content-Type"] = "application/json";
      init.body = JSON.stringify(body);
    }
    return fetch(url, init).then(function (r) {
      if (r.status === 204) return { ok: r.ok, status: r.status, data: null };
      return r.json()
        .then(function (d) { return { ok: r.ok, status: r.status, data: d }; })
        .catch(function () { return { ok: r.ok, status: r.status, data: null }; });
    });
  }

  function money(kopecks) {
    return (kopecks / 100).toLocaleString("ru-RU", { maximumFractionDigits: 2 }) + " ₽";
  }

  function when(iso) {
    var d = new Date(iso);
    return d.toLocaleString("ru-RU", {
      day: "2-digit", month: "2-digit", year: "2-digit",
      hour: "2-digit", minute: "2-digit"
    });
  }

  var ORDER_STATUS = {
    new: "Новый", awaiting_payment: "Ждёт оплаты", paid: "Оплачен",
    packing: "Сборка", shipped: "Отгружен", delivered: "Доставлен",
    cancelled: "Отменён", refunded: "Возврат"
  };
  var DELIVERY = {
    courier_msk_spb: "Курьер (Москва / СПб)",
    cdek_pickup: "СДЭК, пункт выдачи",
    cdek_courier: "СДЭК, курьер"
  };
  var TICKET_STATUS = {
    open: "Открыт", in_progress: "В работе", resolved: "Решён", closed: "Закрыт"
  };
  var ROLE = {
    customer: "Покупатель", support: "Поддержка",
    warehouse: "Склад", admin: "Администратор"
  };
  var SECTION_TITLE = {
    orders: "Заказы", stock: "Склад", tickets: "Обращения", staff: "Сотрудники"
  };

  function label(map, key) { return map[key] || key; }

  /* Есть ли у вошедшего право. Это косметика: рисовать ли кнопку.
     Настоящая проверка — requireSection на сервере, и она сработает,
     даже если кнопку подделать из консоли браузера. */
  function can(grant) { return !!ctx && ctx.grants.indexOf(grant) >= 0; }

  function note(text, kind) {
    return h("div", { cls: "note " + (kind || "err"), text: text });
  }

  function empty(text) { return h("p", { cls: "empty", text: text }); }

  /* Показать результат действия и перерисовать раздел. */
  function after(res, okText) {
    if (!res.ok) {
      var msg = (res.data && res.data.error) || "Не получилось. Попробуйте ещё раз.";
      view.prepend(note(msg, "err"));
      return false;
    }
    render(current, okText);
    return true;
  }

  /* ---------- раздел: заказы ---------- */

  function renderOrders(root, flash) {
    var st = state.orders;

    var filter = h("select", {
      on: { change: function () { st.status = this.value; st.query = ""; renderOrders(root); } }
    });
    [["", "В работе"]].concat(Object.keys(ORDER_STATUS).map(function (k) {
      return [k, ORDER_STATUS[k]];
    })).forEach(function (pair) {
      var o = h("option", { text: pair[1], attrs: { value: pair[0] } });
      if (pair[0] === st.status) o.selected = true;
      filter.appendChild(o);
    });

    var search = h("input", {
      attrs: {
        type: "search", value: st.query,
        placeholder: "Номер, почта, телефон или имя",
        style: "min-width:240px"
      },
      on: { keydown: function (e) { if (e.key === "Enter") find(); } }
    });
    function find() { st.query = search.value.trim(); renderOrders(root); }

    var tools = h("div", { cls: "row", attrs: { style: "margin-bottom:14px" } },
      h("span", { cls: "muted", text: "Показать:" }), filter,
      search, h("button", { cls: "act", text: "Найти", on: { click: find } }),
      st.query ? h("button", {
        cls: "act ghost", text: "Сбросить",
        on: { click: function () { st.query = ""; renderOrders(root); } }
      }) : null);

    var hint = can("orders:status")
      ? "Статус меняется только по разрешённым переходам — кнопки показывают то, что доступно из текущего. Поиск ищет по всем заказам, включая завершённые, и фильтр по статусу при этом не действует."
      : "Заказы доступны только для просмотра: статусами занимается склад. Поиск ищет по всем заказам, включая завершённые.";

    fill(root,
      h("h2", { text: "Заказы" }),
      h("p", { cls: "hint", text: hint }),
      flash ? note(flash, "ok") : null,
      tools,
      empty("Загружаем…")
    );

    api("GET", "/api/staff/orders?status=" + encodeURIComponent(st.query ? "" : st.status) +
      "&q=" + encodeURIComponent(st.query)).then(function (res) {
      if (!res.ok) { root.appendChild(note("Не удалось загрузить заказы.")); return; }
      var list = res.data;
      var box = h("div", {});
      if (!list.length) box.appendChild(empty(st.query ? "Ничего не нашлось." : "Заказов нет."));
      list.forEach(function (o) { box.appendChild(orderCard(o)); });
      root.lastChild.replaceWith(box);
    });
  }

  /* withActions = false — карточка только для чтения: так заказ
     показывается внутри обращения. Кнопки переходов появляются
     ещё и по праву, а не только по этому флагу. */
  function orderCard(o, withActions) {
    var items = h("ul", { cls: "muted", attrs: { style: "margin:8px 0;padding-left:18px" } });
    o.items.forEach(function (it) {
      items.appendChild(h("li", { text: it.name + " × " + it.qty }));
    });

    var actions = h("div", { cls: "row", attrs: { style: "margin-top:10px" } });
    var steps = withActions === false || !can("orders:status") ? [] : (o.next_statuses || []);
    steps.forEach(function (to) {
      actions.appendChild(h("button", {
        cls: "act ghost", text: label(ORDER_STATUS, to),
        on: {
          click: function () {
            var note_ = to === "cancelled" || to === "refunded"
              ? prompt("Причина (попадёт в историю заказа):") : "";
            if (note_ === null) return;
            this.disabled = true;
            api("POST", "/api/staff/orders/" + o.id + "/status", { to: to, note: note_ })
              .then(function (res) { after(res, "Заказ №" + o.id + " → " + label(ORDER_STATUS, to)); });
          }
        }
      }));
    });

    return h("div", { cls: "card" },
      h("div", { cls: "row between" },
        h("h3", { text: "Заказ №" + o.id }),
        h("span", { cls: "pill" + (o.status === "cancelled" || o.status === "refunded" ? " warn" : ""), text: label(ORDER_STATUS, o.status) })),
      h("div", { cls: "muted", text: when(o.created_at) + " · " + money(o.total_kopecks) }),
      items,
      h("div", { cls: "muted", text: o.recipient_name + " · " + o.phone + " · " + o.email }),
      h("div", { cls: "muted", text: label(DELIVERY, o.delivery_method) + ": " + o.city + ", " + o.address + (o.postcode ? ", " + o.postcode : "") }),
      o.comment ? h("div", { cls: "muted", attrs: { style: "margin-top:6px" }, text: "Комментарий: " + o.comment }) : null,
      actions
    );
  }

  /* ---------- раздел: склад ---------- */

  function renderStock(root, flash) {
    fill(root,
      h("h2", { text: "Склад" }),
      h("p", { cls: "hint", text: "Остаток меняется только через движение: приёмку, списание или инвентаризацию. Каждое движение остаётся в журнале." }),
      flash ? note(flash, "ok") : null,
      empty("Загружаем…")
    );

    api("GET", "/api/staff/stock").then(function (res) {
      if (!res.ok) { root.appendChild(note("Не удалось загрузить остатки.")); return; }
      var products = res.data;

      var table = h("table", {},
        h("thead", {}, h("tr", {},
          h("th", { text: "Товар" }), h("th", { text: "Остаток" }),
          h("th", { text: "Учёт" }), h("th", { text: "На витрине" }))));
      var tbody = h("tbody", {});
      products.forEach(function (p) {
        tbody.appendChild(h("tr", {},
          h("td", {}, h("strong", { text: p.name }), h("div", { cls: "muted", text: p.slug })),
          h("td", { text: p.track_stock ? String(p.stock) : "—" }),
          h("td", { text: p.track_stock ? "ведётся" : "нет" }),
          h("td", { text: p.is_active ? "да" : "нет" })));
      });
      table.appendChild(tbody);

      root.lastChild.replaceWith(h("div", {},
        h("div", { cls: "table-wrap", attrs: { style: "margin-bottom:20px" } }, table),
        stockForm(products)));
    });
  }

  function stockForm(products) {
    var slug = h("select", {});
    products.forEach(function (p) {
      slug.appendChild(h("option", { text: p.name, attrs: { value: p.slug } }));
    });
    var reason = h("select", {});
    [["receipt", "Приёмка"], ["writeoff", "Списание (брак, срок)"], ["recount", "Инвентаризация"]]
      .forEach(function (pair) {
        reason.appendChild(h("option", { text: pair[1], attrs: { value: pair[0] } }));
      });
    var qty = h("input", { attrs: { type: "number", min: "0", value: "1", style: "width:110px" } });
    var doc = h("input", { attrs: { placeholder: "напр. ТОРГ-12 №417", style: "width:200px" } });
    var comment = h("input", { attrs: { placeholder: "необязательно", style: "width:220px" } });
    var qtyLabel = h("span", { text: "Количество" });

    reason.addEventListener("change", function () {
      qtyLabel.textContent = this.value === "recount" ? "Фактический остаток" : "Количество";
      doc.parentElement.hidden = this.value !== "receipt";
    });

    var submit = h("button", {
      cls: "act", text: "Провести",
      on: {
        click: function () {
          var btn = this;
          btn.disabled = true;
          api("POST", "/api/staff/stock", {
            slug: slug.value, reason: reason.value, qty: Number(qty.value),
            doc: doc.value.trim(), note: comment.value.trim()
          }).then(function (res) {
            btn.disabled = false;
            after(res, "Проведено. Остаток: " + (res.data ? res.data.stock : "—"));
          });
        }
      }
    });

    return h("div", { cls: "card" },
      h("h3", { text: "Провести движение" }),
      h("p", { cls: "muted", text: "Номер документа защищает от двойной приёмки: одну накладную дважды не проведёшь." }),
      h("div", { cls: "row", attrs: { style: "margin-top:12px;align-items:flex-end" } },
        h("label", { cls: "field" }, "Товар", slug),
        h("label", { cls: "field" }, "Операция", reason),
        h("label", { cls: "field" }, qtyLabel, qty),
        h("label", { cls: "field" }, "Документ", doc),
        h("label", { cls: "field" }, "Комментарий", comment),
        submit));
  }

  /* ---------- раздел: обращения ---------- */

  function renderTickets(root, flash) {
    var st = state.tickets;
    var tabs = h("div", { cls: "row", attrs: { style: "margin-bottom:14px" } });
    [["free", "Свободные"], ["mine", "Мои"], ["all", "Все"]].forEach(function (pair) {
      tabs.appendChild(h("button", {
        cls: "act " + (pair[0] === st.queue ? "" : "ghost"), text: pair[1],
        on: { click: function () { st.queue = pair[0]; renderTickets(root); } }
      }));
    });

    fill(root,
      h("h2", { text: "Обращения" }),
      h("p", { cls: "hint", text: "«Взять себе» переводит обращение в работу. Внутренние заметки видны только сотрудникам — клиент их не получит." }),
      h("p", { cls: "hint", text: "«Решён» — мы ответили, но клиент может дописать, и тогда обращение само вернётся в работу. «Закрыт» — переписка заморожена: клиенту придётся создать новое обращение." }),
      flash ? note(flash, "ok") : null,
      tabs,
      empty("Загружаем…")
    );

    api("GET", "/api/staff/tickets?queue=" + st.queue).then(function (res) {
      if (!res.ok) { root.appendChild(note("Не удалось загрузить обращения.")); return; }
      var box = h("div", {});
      if (!res.data.length) box.appendChild(empty("Здесь пусто."));
      res.data.forEach(function (t) { box.appendChild(ticketCard(t, st.queue)); });
      root.lastChild.replaceWith(box);
    });
  }

  function ticketCard(t, queue) {
    var body = h("div", { cls: "stack", attrs: { hidden: "hidden" } });
    var opened = false;

    var toggle = h("button", {
      cls: "act ghost", text: "Открыть переписку",
      on: {
        click: function () {
          opened = !opened;
          body.hidden = !opened;
          this.textContent = opened ? "Свернуть" : "Открыть переписку";
          if (opened && !body.dataset.loaded) loadThread(t, body);
        }
      }
    });

    var actions = h("div", { cls: "row", attrs: { style: "margin-top:10px" } }, toggle);

    actions.appendChild(h("button", {
      cls: "act", text: t.assignee_id === (ctx.user && ctx.user.id) ? "Вернуть в очередь" : "Взять себе",
      on: {
        click: function () {
          var mine = t.assignee_id !== ctx.user.id;
          this.disabled = true;
          api("POST", "/api/staff/tickets/" + t.id + "/assign", { mine: mine })
            .then(function (res) { after(res, mine ? "Обращение взято в работу." : "Обращение вернулось в очередь."); });
        }
      }
    }));

    /* Раньше здесь был список всех четырёх статусов, и агент мог
       поставить любой в любой момент. Теперь предлагаем только шаги,
       которые имеют смысл из текущего состояния. Сервер по-прежнему
       принимает любой статус — это аварийный выход, а не сценарий. */
    var flow = [];
    if (t.status === "open" || t.status === "in_progress") flow.push(["resolved", "Решён"]);
    if (t.status === "resolved" || t.status === "closed") {
      flow.push([t.assignee_id ? "in_progress" : "open", "Вернуть в работу"]);
    }
    if (t.status !== "closed") flow.push(["closed", "Закрыть"]);

    flow.forEach(function (pair) {
      actions.appendChild(h("button", {
        cls: "act ghost", text: pair[1],
        on: {
          click: function () {
            if (pair[0] === "closed" &&
              !confirm("Закрыть обращение? Клиент не сможет дописать в эту переписку — только создать новое.")) return;
            this.disabled = true;
            api("POST", "/api/staff/tickets/" + t.id + "/status", { status: pair[0] })
              .then(function (res) { after(res, "Обращение №" + t.id + " → " + label(TICKET_STATUS, pair[0])); });
          }
        }
      }));
    });

    /* Заказ, из-за которого написали. Без него на «где мой заказ»
       ответить нечем: раньше на карточке был только номер. */
    var orderBox = null;
    if (t.order_id && can("orders")) {
      orderBox = h("div", { attrs: { hidden: "hidden" } });
      actions.appendChild(h("button", {
        cls: "act ghost", text: "Заказ №" + t.order_id,
        on: {
          click: function () {
            orderBox.hidden = !orderBox.hidden;
            this.textContent = orderBox.hidden ? "Заказ №" + t.order_id : "Скрыть заказ";
            if (!orderBox.hidden && !orderBox.dataset.loaded) {
              orderBox.dataset.loaded = "1";
              fill(orderBox, empty("Загружаем заказ…"));
              api("GET", "/api/staff/orders/" + t.order_id).then(function (res) {
                if (!res.ok) { fill(orderBox, note("Не удалось загрузить заказ.")); return; }
                fill(orderBox, orderCard(res.data, false));
              });
            }
          }
        }
      }));
    }

    return h("div", { cls: "card" },
      h("div", { cls: "row between" },
        h("h3", { text: "№" + t.id + " · " + t.subject }),
        h("span", { cls: "pill" + (t.status === "open" ? " warn" : ""), text: label(TICKET_STATUS, t.status) })),
      h("div", { cls: "muted", text: t.customer_name + " · " + t.customer_email + " · " + when(t.updated_at) }),
      h("div", { cls: "muted", text: (t.assignee_name ? "Ведёт: " + t.assignee_name : "Никто не взял") + " · сообщений: " + t.messages + (t.order_id ? " · заказ №" + t.order_id : "") }),
      actions, orderBox, body);
  }

  function loadThread(t, box) {
    box.dataset.loaded = "1";
    fill(box, empty("Загружаем переписку…"));
    api("GET", "/api/tickets/" + t.id).then(function (res) {
      if (!res.ok) { fill(box, note("Не удалось загрузить переписку.")); return; }
      var thread = h("div", { cls: "stack", attrs: { style: "margin-top:12px" } });
      res.data.messages.forEach(function (m) {
        thread.appendChild(h("div", { cls: "msg" + (m.is_internal ? " internal" : m.from_support ? " staff" : "") },
          h("div", { cls: "meta", text: m.author + " · " + when(m.created_at) + (m.is_internal ? " · внутренняя заметка" : "") }),
          h("div", { text: m.body })));
      });

      var text = h("textarea", { attrs: { placeholder: "Ответ клиенту…" } });
      var internal = h("input", { attrs: { type: "checkbox" } });
      var send = h("button", {
        cls: "act", text: "Отправить",
        on: {
          click: function () {
            var btn = this;
            if (!text.value.trim()) return;
            btn.disabled = true;
            api("POST", "/api/tickets/" + t.id + "/messages",
              { body: text.value.trim(), internal: internal.checked })
              .then(function (res) {
                btn.disabled = false;
                if (!res.ok) {
                  box.prepend(note((res.data && res.data.error) || "Не удалось отправить."));
                  return;
                }
                text.value = "";
                delete box.dataset.loaded;
                loadThread(t, box);
              });
          }
        }
      });

      thread.appendChild(h("div", { attrs: { style: "margin-top:12px" } },
        text,
        h("div", { cls: "row", attrs: { style: "margin-top:8px" } },
          send,
          h("label", { cls: "row", attrs: { style: "gap:6px;font-size:13px" } },
            internal, "внутренняя заметка (клиент не увидит)"))));
      fill(box, thread);
    });
  }

  /* ---------- раздел: сотрудники ---------- */

  function renderStaff(root, flash) {
    fill(root,
      h("h2", { text: "Сотрудники" }),
      h("p", { cls: "hint", text: "Нанимают приглашением: система выдаёт одноразовую ссылку на трое суток. Публичной регистрации сотрудников нет." }),
      flash ? note(flash, "ok") : null,
      empty("Загружаем…")
    );

    api("GET", "/api/staff/people").then(function (res) {
      if (!res.ok) { root.appendChild(note("Не удалось загрузить список.")); return; }
      root.lastChild.replaceWith(h("div", {},
        inviteForm(res.data.roles),
        pendingInvites(res.data.invites),
        staffTable(res.data.staff)));
    });
  }

  function inviteForm(roles) {
    var email = h("input", { attrs: { type: "email", placeholder: "почта нового сотрудника", style: "width:260px" } });
    var role = h("select", {});
    roles.forEach(function (r) {
      role.appendChild(h("option", { text: label(ROLE, r), attrs: { value: r } }));
    });
    var out = h("div", {});

    return h("div", { cls: "card" },
      h("h3", { text: "Пригласить" }),
      h("div", { cls: "row", attrs: { style: "margin-top:10px;align-items:flex-end" } },
        h("label", { cls: "field" }, "E-mail", email),
        h("label", { cls: "field" }, "Роль", role),
        h("button", {
          cls: "act", text: "Создать ссылку",
          on: {
            click: function () {
              var btn = this;
              btn.disabled = true;
              api("POST", "/api/staff/invites", { email: email.value.trim(), role: role.value })
                .then(function (res) {
                  btn.disabled = false;
                  if (!res.ok) {
                    fill(out, note((res.data && res.data.error) || "Не получилось."));
                    return;
                  }
                  email.value = "";
                  fill(out,
                    note("Ссылка создана и отправлена письмом. Она одноразовая и живёт трое суток — можно продублировать её лично.", "ok"),
                    h("code", { text: res.data.invite_url }));
                });
            }
          }
        })),
      h("p", { cls: "muted", attrs: { style: "margin-top:10px" }, text: "Письмо со ссылкой уходит автоматически. Пока почтовый ящик магазина не подключён, оно печатается в лог сервера — ссылку ниже передайте сотруднику сами." }),
      out);
  }

  function pendingInvites(invites) {
    if (!invites.length) return h("div", {});
    var box = h("div", { cls: "card" }, h("h3", { text: "Ждут ответа" }));
    invites.forEach(function (i) {
      box.appendChild(h("div", { cls: "row between", attrs: { style: "margin-top:8px" } },
        h("span", {}, h("strong", { text: i.email }),
          h("span", { cls: "muted", text: " · " + label(ROLE, i.role) + " · до " + when(i.expires_at) })),
        h("button", {
          cls: "act danger", text: "Отозвать",
          on: {
            click: function () {
              api("POST", "/api/staff/invites/" + i.id + "/revoke")
                .then(function (res) { after(res, "Приглашение отозвано."); });
            }
          }
        })));
    });
    return box;
  }

  function staffTable(staff) {
    var tbody = h("tbody", {});
    staff.forEach(function (m) {
      var self = m.id === ctx.user.id;

      var roleSel = h("select", {
        on: {
          change: function () {
            var to = this.value;
            api("POST", "/api/staff/users/" + m.id + "/role", { role: to })
              .then(function (res) { after(res, m.name + ": роль изменена."); });
          }
        }
      });
      ["support", "warehouse", "admin", "customer"].forEach(function (r) {
        var o = h("option", { text: label(ROLE, r), attrs: { value: r } });
        if (r === m.role) o.selected = true;
        roleSel.appendChild(o);
      });
      if (self) roleSel.disabled = true;

      var toggle = h("button", {
        cls: "act " + (m.is_active ? "danger" : "ghost"),
        text: m.is_active ? "Уволить" : "Восстановить",
        on: {
          click: function () {
            if (m.is_active && !confirm("Уволить «" + m.name + "»? Сессии будут закрыты сразу, история останется.")) return;
            api("POST", "/api/staff/users/" + m.id + "/active", { is_active: !m.is_active })
              .then(function (res) { after(res, m.name + (m.is_active ? " уволен." : " восстановлен.")); });
          }
        }
      });
      if (self) toggle.disabled = true;

      tbody.appendChild(h("tr", {},
        h("td", {}, h("strong", { text: m.name + (self ? " (это вы)" : "") }),
          h("div", { cls: "muted", text: m.email })),
        h("td", {}, roleSel),
        h("td", {}, h("span", { cls: "pill " + (m.is_active ? "ok" : "warn"), text: m.is_active ? "работает" : "уволен" })),
        h("td", { cls: "muted", text: when(m.joined_at) }),
        h("td", {}, toggle)));
    });

    return h("div", { cls: "table-wrap" },
      h("table", {},
        h("thead", {}, h("tr", {},
          h("th", { text: "Сотрудник" }), h("th", { text: "Роль" }),
          h("th", { text: "Статус" }), h("th", { text: "В команде с" }), h("th", { text: "" }))),
        tbody));
  }

  /* ---------- каркас ---------- */

  var RENDER = {
    orders: renderOrders, stock: renderStock,
    tickets: renderTickets, staff: renderStaff
  };

  function render(section, flash) {
    current = section;
    Array.prototype.forEach.call(nav.children, function (b) {
      b.setAttribute("aria-selected", b.dataset.section === section ? "true" : "false");
    });
    location.hash = section;
    RENDER[section](view, flash);
  }

  function start() {
    api("GET", "/api/staff/context").then(function (res) {
      if (res.status === 401) {
        fill(view, empty("Вы не вошли в аккаунт."),
          h("p", { cls: "empty" }, h("a", { cls: "btn", text: "Войти", attrs: { href: "/account.html" } })));
        return;
      }
      if (!res.ok) { fill(view, note("Не удалось загрузить панель.")); return; }
      ctx = res.data;

      fill(document.querySelector("[data-who]"),
        document.createTextNode(ctx.user.name),
        h("span", { cls: "role", text: label(ROLE, ctx.user.role) }));

      if (!ctx.sections.length) {
        fill(view, empty("У вашей учётной записи нет доступа к панели."));
        return;
      }
      ctx.sections.forEach(function (s) {
        nav.appendChild(h("button", {
          text: label(SECTION_TITLE, s), attrs: { "data-section": s },
          on: { click: function () { render(s); } }
        }));
      });

      var wanted = location.hash.replace("#", "");
      render(ctx.sections.indexOf(wanted) >= 0 ? wanted : ctx.sections[0]);
    });
  }

  document.querySelector("[data-logout]").addEventListener("click", function () {
    api("POST", "/api/logout").then(function () { location.href = "/"; });
  });

  start();
})();
