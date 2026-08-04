package web

import (
	"log"
	"net"
	"net/http"
	"time"
)

// Content-Security-Policy для сайта. Собран под то, что реально грузят
// страницы: шрифты Google, инлайновые <style>-атрибуты и маленький
// инлайновый скрипт-переключатель линейки в <head>.
//
//   - script-src 'unsafe-inline' — из-за инлайн-скрипта в <head>, который
//     обязан отработать до отрисовки (иначе страница мигает зелёным).
//   - style-src 'unsafe-inline' — по всей вёрстке рассыпаны style="…".
//   - frame-ancestors 'none' — сайт нельзя встроить в чужой <iframe>
//     (защита от кликджекинга), это современная замена X-Frame-Options.
//
// Когда захотим ужесточить: вынести инлайн-скрипт в хэш и убрать
// 'unsafe-inline' из script-src.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'unsafe-inline'; " +
	"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src 'self' https://fonts.gstatic.com; " +
	"img-src 'self' data:; " +
	"connect-src 'self'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// securityHeaders добавляет к каждому ответу браузерные заголовки защиты.
// Ставятся до next.ServeHTTP, чтобы попасть и в статику, и в API.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff") // не угадывать MIME-тип
		h.Set("X-Frame-Options", "DENY")           // не встраивать в iframe (для старых браузеров)
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		// HSTS имеет смысл только на HTTPS; включим вместе с TLS:
		// h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

// statusRecorder подменяет http.ResponseWriter, чтобы запомнить код ответа
// и размер тела: сам ResponseWriter обратно их не отдаёт.
//
// Встроенный http.ResponseWriter даёт нам все его методы бесплатно —
// переопределяем только два нужных.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (rec *statusRecorder) WriteHeader(code int) {
	rec.status = code
	rec.ResponseWriter.WriteHeader(code)
}

func (rec *statusRecorder) Write(b []byte) (int, error) {
	n, err := rec.ResponseWriter.Write(b)
	rec.bytes += n
	return n, err
}

// requestLog пишет строку на каждый запрос: кто, что просил, чем кончилось
// и сколько это заняло. Без такого лога на вопрос «почему сайт тормозит»
// ответить нечем.
//
// Вешаем самым внешним слоем, чтобы в лог попадали в том числе ответы,
// которые сформировали middleware внутри.
func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		// Если обработчик не позвал WriteHeader явно, Go отдаст 200 —
		// с тем же значением и начинаем.
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		log.Printf("%s %s %s → %d, %d Б, %s",
			clientIP(r), r.Method, r.URL.Path,
			rec.status, rec.bytes, time.Since(start).Round(time.Millisecond))
	})
}

// clientIP возвращает адрес клиента без порта — ключ для рейт-лимита.
// Берём RemoteAddr напрямую: заголовкам вроде X-Forwarded-For доверять
// нельзя, их подделывают. Когда поставим перед сервисом nginx/Caddy,
// читать реальный IP нужно будет из доверенного заголовка прокси.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
