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
	// Когда в последний раз проходили по всей карте и выбрасывали
	// ключи, о которых давно ничего не слышно.
	lastSweep time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		hits:      make(map[string][]time.Time),
		limit:     limit,
		window:    window,
		lastSweep: time.Now(),
	}
}

// allow фиксирует попытку по ключу и говорит, укладывается ли клиент в
// лимит. false — попыток слишком много, запрос надо отклонить.
func (rl *rateLimiter) allow(key string) bool {
	now := time.Now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Раз в окно проходим по всей карте: без этого ключи копятся вечно.
	// Чистка «по своему ключу» тут не спасает — зашедший однажды адрес
	// больше не возвращается, и убрать его некому.
	if now.Sub(rl.lastSweep) > rl.window {
		rl.sweep(cutoff)
		rl.lastSweep = now
	}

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

// sweep выбрасывает ключи, у которых не осталось свежих попыток.
// Вызывать под захваченным мьютексом.
//
// Проход по всей карте — операция дорогая, поэтому она и делается раз
// в окно, а не на каждый запрос. Записей здесь столько, сколько разных
// IP заходило за это время: для нашего трафика это сотни, не миллионы.
func (rl *rateLimiter) sweep(cutoff time.Time) {
	for key, times := range rl.hits {
		fresh := false
		for _, t := range times {
			if t.After(cutoff) {
				fresh = true
				break
			}
		}
		if !fresh {
			delete(rl.hits, key)
		}
	}
}
