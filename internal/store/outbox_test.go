package store

import (
	"testing"
	"time"
)

// Пауза между попытками растёт вдвое и упирается в потолок.
// Проверяем именно потолок: без него шестая попытка ушла бы на полчаса,
// десятая — на восемь часов, и «письмо придёт завтра» стало бы правдой.
func TestRetryDelay(t *testing.T) {
	cases := []struct {
		attempts int
		want     time.Duration
	}{
		{0, time.Minute}, // на всякий случай: считаем как первую
		{1, time.Minute},
		{2, 2 * time.Minute},
		{3, 4 * time.Minute},
		{4, 8 * time.Minute},
		{5, 16 * time.Minute},
		{6, 30 * time.Minute}, // 32 минуты обрезаны потолком
		{20, 30 * time.Minute},
	}
	for _, c := range cases {
		if got := retryDelay(c.attempts); got != c.want {
			t.Errorf("retryDelay(%d) = %v, ожидали %v", c.attempts, got, c.want)
		}
	}
}

// Пауза никогда не должна быть нулевой: иначе воркер возьмёт упавшую
// задачу тем же заходом и будет крутить её в цикле без остановки.
func TestRetryDelayNeverZero(t *testing.T) {
	for i := range 30 {
		if d := retryDelay(i); d <= 0 {
			t.Fatalf("retryDelay(%d) = %v — воркер уйдёт в busy loop", i, d)
		}
	}
}
