package web

import (
	"encoding/json"
	"log"
	"mime"
	"net/http"
)

// writeJSON отправляет ответ с данными.
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Print("writeJSON: ", err)
	}
}

// jsonError — ошибка в формате {"error": "текст"}.
// Текст показывается пользователю, поэтому пишем по-русски и без деталей.
func jsonError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// serverError логирует настоящую причину, а наружу отдаёт общий текст:
// внутренности (SQL, пути) пользователю знать не нужно.
func serverError(w http.ResponseWriter, err error) {
	log.Print("ошибка сервера: ", err)
	jsonError(w, http.StatusInternalServerError, "Внутренняя ошибка сервера. Попробуйте позже.")
}

// readJSON читает тело запроса в dst. Лимит 1 МБ — от случайных
// и злонамеренных гигантских тел.
func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	// Требуем Content-Type: application/json. Заодно это отсекает CSRF
	// через сторонние HTML-формы — они такой тип отправить не могут.
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		jsonError(w, http.StatusUnsupportedMediaType, "Ожидается формат application/json.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		jsonError(w, http.StatusBadRequest, "Некорректный запрос.")
		return false
	}
	return true
}
