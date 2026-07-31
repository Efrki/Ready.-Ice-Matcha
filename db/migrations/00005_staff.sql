-- ============================================================
-- Сотрудники: роли, найм по приглашению, увольнение.
--
-- Три решения, которые стоит объяснить:
--
--   1. Роль — по-прежнему колонка с CHECK, а не таблица ролей и прав.
--      Ролей четыре, меняться на лету они не должны. Таблица прав
--      понадобится, если появится «этому можно склад, но только
--      на чтение» — сейчас такого требования нет.
--
--   2. Увольнение — это is_active = false, а НЕ удаление строки.
--      Удалить сотрудника нельзя: на нём висят его ответы в тикетах
--      и движения по складу. История важнее чистоты таблицы.
--
--   3. Приглашения хранят не токен, а его SHA-256 хэш — ровно как
--      пароли. Утечка базы не даёт возможности принять приглашение.
-- ============================================================

-- +goose Up

-- ------------------------------------------------------------
-- Роли и увольнение
-- ------------------------------------------------------------

ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN (
    'customer',  -- покупатель
    'support',   -- поддержка: тикеты
    'warehouse', -- склад: заказы и остатки
    'admin'));   -- всё сразу + найм

ALTER TABLE users ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT true;

-- Уволенных не ищем в общих списках — частичный индекс под выборку
-- «действующие сотрудники».
CREATE INDEX users_staff ON users (role) WHERE role <> 'customer' AND is_active;

-- ------------------------------------------------------------
-- Внутренние заметки в тикетах
-- ------------------------------------------------------------

-- Заметка видна только сотрудникам: «звонил, обещал прислать фото»,
-- «постоянный клиент, был возврат». Клиенту такое показывать нельзя,
-- поэтому фильтр по этому полю стоит в SQL, а не в шаблоне.
ALTER TABLE ticket_messages ADD COLUMN is_internal BOOLEAN NOT NULL DEFAULT false;

-- ------------------------------------------------------------
-- Приглашения на работу
-- ------------------------------------------------------------

-- Публичной регистрации сотрудников нет и быть не должно: иначе роль
-- саппорта сможет получить кто угодно, кто угадал адрес страницы.
-- Админ вводит e-mail и роль, система отдаёт одноразовую ссылку.
CREATE TABLE staff_invites (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email       CITEXT NOT NULL,
    role        TEXT   NOT NULL CHECK (role IN ('support', 'warehouse', 'admin')),
    -- SHA-256 от токена из ссылки. Сам токен есть только у приглашённого.
    token_hash  TEXT   NOT NULL UNIQUE,
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    expires_at  TIMESTAMPTZ NOT NULL,
    accepted_at TIMESTAMPTZ,
    accepted_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Одно живое приглашение на адрес: повторная отправка отзывает старое
-- (это делает код, индекс лишь страхует от гонки).
CREATE UNIQUE INDEX staff_invites_pending
    ON staff_invites (email) WHERE accepted_at IS NULL;

-- +goose Down
DROP TABLE staff_invites;
ALTER TABLE ticket_messages DROP COLUMN is_internal;
DROP INDEX users_staff;
ALTER TABLE users DROP COLUMN is_active;
ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('customer', 'support'));
