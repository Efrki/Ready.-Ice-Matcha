// Точка входа. Держим main маленьким: собрать зависимости, поднять сервер.
package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	mux := http.NewServeMux()
	// Статика site_1: / отдаёт index.html, остальные пути — файлы как есть.
	mux.Handle("/", http.FileServer(http.Dir("site_1")))

	log.Printf("сервер запущен: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
