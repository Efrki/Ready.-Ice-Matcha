-- ============================================================
-- Ready. Matcha Ice — базовая схема (PostgreSQL 14+)
-- Основа: site_1 (итоговый дизайн).
-- Деньги хранятся в копейках (INTEGER) — без ошибок округления float.
-- Роли: две фиксированные (customer / support) — колонка с CHECK,
-- отдельные таблицы ролей не нужны, пока роли не станут динамическими.
-- ============================================================

-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext; -- регистронезависимые e-mail

-- Автообновление updated_at
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION set_updated_at() RETURNS trigger AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- ------------------------------------------------------------
-- Пользователи
-- ------------------------------------------------------------

CREATE TABLE users (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email          CITEXT NOT NULL UNIQUE,
    password_hash  TEXT   NOT NULL,
    name           TEXT   NOT NULL,
    phone          TEXT,
    role           TEXT   NOT NULL DEFAULT 'customer'
                   CHECK (role IN ('customer', 'support')),
    -- 152-ФЗ: фиксируем факт и момент согласия из чекбокса регистрации
    pd_consent_at  TIMESTAMPTZ NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TRIGGER trg_users_updated
    BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Сохранённые адреса доставки (в ЛК показывается адрес;
-- у пользователя их может стать несколько)
CREATE TABLE addresses (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    city        TEXT NOT NULL,
    address     TEXT NOT NULL,          -- улица, дом, квартира одной строкой
    postal_code TEXT,
    is_default  BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON addresses (user_id);
-- не больше одного адреса по умолчанию на пользователя
CREATE UNIQUE INDEX addresses_one_default
    ON addresses (user_id) WHERE is_default;

-- ------------------------------------------------------------
-- Каталог
-- ------------------------------------------------------------

CREATE TABLE products (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug           TEXT NOT NULL UNIQUE,        -- 'matcha', 'coffee'
    name           TEXT NOT NULL,               -- 'Матча', 'Кофе-матча'
    tags           TEXT[] NOT NULL DEFAULT '{}',-- '9 кубиков', 'без сахара'…
    description    TEXT NOT NULL,
    composition    TEXT NOT NULL,               -- юр-поле «Состав»
    package_info   TEXT NOT NULL,               -- юр-поле «Упаковка»
    storage_info   TEXT NOT NULL,               -- юр-поле «Хранение»
    price_kopecks  INTEGER NOT NULL CHECK (price_kopecks > 0),
    image_path     TEXT NOT NULL,
    badge          TEXT,                        -- 'Хит продаж' и т.п.
    is_active      BOOLEAN NOT NULL DEFAULT true,
    sort_order     INTEGER NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TRIGGER trg_products_updated
    BEFORE UPDATE ON products FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ------------------------------------------------------------
-- Корзина авторизованного пользователя
-- (у гостей корзина живёт в localStorage, как в прототипе;
-- после входа переносится сюда)
-- ------------------------------------------------------------

CREATE TABLE cart_items (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_id BIGINT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    qty        INTEGER NOT NULL CHECK (qty > 0),
    added_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, product_id)
);

-- ------------------------------------------------------------
-- Заказы
-- id начинается с 1000 и служит публичным номером заказа (№1042 в ЛК)
-- ------------------------------------------------------------

CREATE TABLE orders (
    id                BIGINT GENERATED ALWAYS AS IDENTITY (START WITH 1000) PRIMARY KEY,
    -- NULL = гостевой заказ; контакты ниже обязательны в любом случае
    customer_id       BIGINT REFERENCES users(id) ON DELETE SET NULL,
    status            TEXT NOT NULL DEFAULT 'new'
                      CHECK (status IN ('new', 'paid', 'shipped',
                                        'delivered', 'cancelled', 'refunded')),

    -- Снапшот контактов на момент заказа (54-ФЗ: e-mail нужен для чека)
    recipient_name    TEXT NOT NULL,
    email             CITEXT NOT NULL,
    phone             TEXT NOT NULL,

    -- Доставка: способ + снапшот адреса (правка адреса в ЛК
    -- не должна менять уже оформленные заказы)
    delivery_method   TEXT NOT NULL
                      CHECK (delivery_method IN ('courier_msk_spb',
                                                 'cdek_pickup', 'cdek_courier')),
    delivery_city     TEXT NOT NULL,
    delivery_address  TEXT NOT NULL,   -- для cdek_pickup — адрес пункта выдачи
    delivery_postcode TEXT,

    -- Суммы в копейках; total хранится явно и сверяется CHECK'ом
    subtotal_kopecks  INTEGER NOT NULL CHECK (subtotal_kopecks >= 0),
    delivery_kopecks  INTEGER NOT NULL DEFAULT 0 CHECK (delivery_kopecks >= 0),
    total_kopecks     INTEGER NOT NULL,
    CHECK (total_kopecks = subtotal_kopecks + delivery_kopecks),

    -- Чекбокс «принимаю оферту и правила возврата» из корзины
    offer_accepted_at TIMESTAMPTZ NOT NULL,

    comment           TEXT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TRIGGER trg_orders_updated
    BEFORE UPDATE ON orders FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ON orders (customer_id);
CREATE INDEX ON orders (status) WHERE status NOT IN ('delivered', 'cancelled', 'refunded');

-- Позиции заказа: имя и цена — снапшоты
-- (смена цены в каталоге не переписывает историю заказов)
CREATE TABLE order_items (
    id                 BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id           BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    product_id         BIGINT REFERENCES products(id) ON DELETE SET NULL,
    product_name       TEXT NOT NULL,
    unit_price_kopecks INTEGER NOT NULL CHECK (unit_price_kopecks > 0),
    qty                INTEGER NOT NULL CHECK (qty > 0)
);

CREATE INDEX ON order_items (order_id);

-- ------------------------------------------------------------
-- Платежи (карта онлайн / СБП / при получении)
-- Отдельная таблица: у заказа может быть неудачная попытка,
-- затем успешная, затем возврат — это история, а не поле заказа
-- ------------------------------------------------------------

CREATE TABLE payments (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id        BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    method          TEXT NOT NULL
                    CHECK (method IN ('card_online', 'sbp', 'on_delivery')),
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'succeeded', 'failed', 'refunded')),
    amount_kopecks  INTEGER NOT NULL CHECK (amount_kopecks > 0),
    provider        TEXT,             -- 'yookassa', 'tinkoff'…
    external_id     TEXT,             -- id платежа на стороне провайдера
    receipt_url     TEXT,             -- ссылка на чек (54-ФЗ)
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TRIGGER trg_payments_updated
    BEFORE UPDATE ON payments FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ON payments (order_id);
CREATE UNIQUE INDEX payments_external ON payments (provider, external_id)
    WHERE external_id IS NOT NULL;    -- идемпотентность вебхуков провайдера

-- ------------------------------------------------------------
-- Поддержка: тикет = шапка, переписка = отдельная таблица
-- ------------------------------------------------------------

CREATE TABLE tickets (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- «где мой заказ №1042» — тикет может ссылаться на заказ
    order_id    BIGINT REFERENCES orders(id) ON DELETE SET NULL,
    assignee_id BIGINT REFERENCES users(id) ON DELETE SET NULL, -- саппорт
    subject     TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'open'
                CHECK (status IN ('open', 'in_progress', 'resolved', 'closed')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at   TIMESTAMPTZ
);

CREATE TRIGGER trg_tickets_updated
    BEFORE UPDATE ON tickets FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX ON tickets (customer_id);
CREATE INDEX ON tickets (order_id);
-- очередь саппорта: только незакрытые
CREATE INDEX tickets_queue ON tickets (assignee_id, created_at)
    WHERE status IN ('open', 'in_progress');

CREATE TABLE ticket_messages (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ticket_id  BIGINT NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    author_id  BIGINT NOT NULL REFERENCES users(id),
    body       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON ticket_messages (ticket_id, created_at);

-- +goose Down
DROP TABLE ticket_messages;
DROP TABLE tickets;
DROP TABLE payments;
DROP TABLE order_items;
DROP TABLE orders;
DROP TABLE cart_items;
DROP TABLE products;
DROP TABLE addresses;
DROP TABLE users;
DROP FUNCTION set_updated_at();
DROP EXTENSION IF EXISTS citext;
