-- Сессии входа. Токен из cookie — первичный ключ; сессия живёт 30 дней
-- (срок задаёт сервер), просроченные строки чистятся при каждом входе.

-- +goose Up
CREATE TABLE sessions (
    token      TEXT PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON sessions (user_id);

-- +goose Down
DROP TABLE sessions;
