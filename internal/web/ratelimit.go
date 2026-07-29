package web

import (
	"sync"
	"time"
)

// rateLimiter — простой лимитер «не больше N попыток за окно» по ключу
// (у нас ключ — IP клиента). Скользящее окно: помним времена последних
// попыток и отбрасываем всё, что старше окна.
//
// Хранится в памяти процесса: перезапуск сервера обнуляет счётчики, а при
// нескольких инстансах лимит будет свой на каждом. Для одного сервера
// небольшого магазина этого достаточно; когда вырастем — вынести в Redis.
type rateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	limit  int
	window time.Duration
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		hits:   make(map[string][]time.Time),
		limit:  limit,
		window: window,
	}
}

// allow фиксирует попытку по ключу и говорит, укладывается ли клиент в
// лимит. false — попыток слишком много, запрос надо отклонить.
func (rl *rateLimiter) allow(key string) bool {
	now := time.Now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Оставляем только попытки внутри окна — заодно чистим старьё по ключу.
	recent := rl.hits[key][:0]
	for _, t := range rl.hits[key] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}

	if len(recent) >= rl.limit {
		rl.hits[key] = recent
		return false
	}
	rl.hits[key] = append(recent, now)
	return true
}
