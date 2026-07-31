-- ============================================================
-- Склад и жизненный цикл заказа.
--
-- Три отдельные вещи, но одна миграция: они бессмысленны по одиночке.
--   1. Остатки товара + журнал движений склада.
--   2. Расширенная статусная машина заказа + история переходов.
--   3. Ключ идемпотентности на заказ.
--
-- Главное правило склада: остаток products.stock меняется ТОЛЬКО
-- вместе со строкой в stock_movements, в одной транзакции. Тогда
-- sum(delta) по товару всегда равна его stock — расхождение означает,
-- что кто-то полез в базу руками, и это видно проверкой.
-- ============================================================

-- +goose Up

-- ------------------------------------------------------------
-- 1. Остатки
-- ------------------------------------------------------------

ALTER TABLE products
    ADD COLUMN stock       INTEGER NOT NULL DEFAULT 0 CHECK (stock >= 0),
    -- Не у всякого товара есть склад: что-то может делаться под заказ.
    -- Для такого track_stock = false, и остаток просто не проверяется.
    ADD COLUMN track_stock BOOLEAN NOT NULL DEFAULT true;

-- Журнал движений: приход, продажа, возврат, списание, пересчёт.
-- Это «бухгалтерия» склада — по нему всегда видно, откуда взялась цифра.
CREATE TABLE stock_movements (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    product_id  BIGINT NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    -- Со знаком: +50 приняли, -3 продали. Ноль смысла не имеет.
    delta       INTEGER NOT NULL CHECK (delta <> 0),
    reason      TEXT NOT NULL CHECK (reason IN (
                    'receipt',   -- приёмка партии на склад
                    'order',     -- списание под заказ
                    'return',    -- возврат на склад (отмена заказа)
                    'writeoff',  -- списание: брак, срок годности
                    'recount')), -- инвентаризация: подогнали под факт
    order_id    BIGINT REFERENCES orders(id) ON DELETE SET NULL,
    -- Кто провёл движение: сотрудник склада. NULL — сделала система (продажа).
    actor_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- Откуда пришли данные. Пока 'manual' (человек) и 'order' (сайт);
    -- когда заказчик определится с 1С — добавится 'import'.
    source      TEXT NOT NULL DEFAULT 'manual'
                CHECK (source IN ('manual', 'order', 'import')),
    -- Номер документа во внешней системе (накладная, выгрузка из 1С).
    -- Нужен, чтобы повторная загрузка того же файла не удвоила остатки.
    external_id TEXT,
    note        TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON stock_movements (product_id, id DESC);
CREATE INDEX ON stock_movements (order_id) WHERE order_id IS NOT NULL;

-- Защита от двойной загрузки одной и той же накладной.
CREATE UNIQUE INDEX stock_movements_external
    ON stock_movements (source, external_id) WHERE external_id IS NOT NULL;

-- ------------------------------------------------------------
-- 2. Статусы заказа
-- ------------------------------------------------------------

-- Было: new → paid → shipped → delivered. Не хватало двух состояний:
--   awaiting_payment — счёт выставлен, ждём деньги от ЮKassa;
--   packing          — оплачено, склад собирает коробку.
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN (
    'new',              -- создан, оплата при получении
    'awaiting_payment', -- ждём оплату онлайн
    'paid',
    'packing',
    'shipped',
    'delivered',
    'cancelled',
    'refunded'));

-- История переходов: кто, когда и из чего перевёл заказ.
-- На вопрос «почему заказ отменён» отвечает именно эта таблица.
CREATE TABLE order_events (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    from_status TEXT,          -- NULL у самого первого события (создание)
    to_status   TEXT NOT NULL,
    actor_kind  TEXT NOT NULL CHECK (actor_kind IN ('customer', 'staff', 'system')),
    actor_id    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    note        TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON order_events (order_id, id);

-- ------------------------------------------------------------
-- 3. Идемпотентность оформления заказа
-- ------------------------------------------------------------

-- Клиент присылает случайный ключ вместе с заказом. Дрогнула рука,
-- отвалилась сеть, пользователь нажал «Оформить» дважды — ключ тот же,
-- заказ останется один. Тот же механизм понадобится вебхукам ЮKassa:
-- она шлёт уведомление об оплате по нескольку раз, это норма.
ALTER TABLE orders ADD COLUMN idempotency_key TEXT;

-- Частичный UNIQUE: у старых заказов ключа нет, NULL'ы уникальности
-- не мешают, но так намерение видно явно.
CREATE UNIQUE INDEX orders_idempotency
    ON orders (idempotency_key) WHERE idempotency_key IS NOT NULL;

-- ------------------------------------------------------------
-- 4. Первичная приёмка каталога
-- ------------------------------------------------------------

-- Все товары получили stock = 0 и track_stock = true, то есть прямо
-- сейчас их нельзя купить. Проводим стартовую приёмку — по 100 штук.
-- ЦИФРА-ЗАГЛУШКА: заменить на реальные остатки, когда заказчик их назовёт.
INSERT INTO stock_movements (product_id, delta, reason, source, note)
SELECT id, 100, 'receipt', 'manual', 'стартовый остаток (заглушка)'
FROM products;

UPDATE products SET stock = 100;

-- +goose Down
DROP TABLE order_events;
DROP INDEX orders_idempotency;
ALTER TABLE orders DROP COLUMN idempotency_key;
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN (
    'new', 'paid', 'shipped', 'delivered', 'cancelled', 'refunded'));
DROP TABLE stock_movements;
ALTER TABLE products DROP COLUMN track_stock, DROP COLUMN stock;
