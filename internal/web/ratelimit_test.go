package web

import (
	"testing"
	"time"
)

func TestRateLimiterAllowsUpToLimit(t *testing.T) {
	rl := newRateLimiter(3, time.Minute)
	for i := 1; i <= 3; i++ {
		if !rl.allow("1.2.3.4") {
			t.Fatalf("попытка %d должна проходить", i)
		}
	}
	if rl.allow("1.2.3.4") {
		t.Error("четвёртая попытка должна быть отклонена")
	}
	// Лимит считается по ключу: сосед по интернету страдать не должен.
	if !rl.allow("5.6.7.8") {
		t.Error("другой адрес не должен попадать под чужой лимит")
	}
}

// Ключи, о которых давно ничего не слышно, обязаны исчезать: адрес
// заходит один раз и больше не возвращается, а карта росла бы вечно.
func TestRateLimiterForgetsOldKeys(t *testing.T) {
	const window = 20 * time.Millisecond
	rl := newRateLimiter(3, window)

	rl.allow("ушёл навсегда")
	time.Sleep(2 * window)
	rl.allow("новый") // любой запрос после окна запускает уборку

	rl.mu.Lock()
	defer rl.mu.Unlock()
	if _, ok := rl.hits["ушёл навсегда"]; ok {
		t.Error("старый ключ остался в памяти — это утечка")
	}
	if _, ok := rl.hits["новый"]; !ok {
		t.Error("свежий ключ не должен вычищаться")
	}
}

// Прошло окно — счётчик снова пуст.
func TestRateLimiterWindowExpires(t *testing.T) {
	const window = 20 * time.Millisecond
	rl := newRateLimiter(1, window)

	if !rl.allow("ip") {
		t.Fatal("первая попытка должна проходить")
	}
	if rl.allow("ip") {
		t.Fatal("вторая попытка внутри окна должна быть отклонена")
	}
	time.Sleep(2 * window)
	if !rl.allow("ip") {
		t.Error("после окна попытки должны разрешаться снова")
	}
}
