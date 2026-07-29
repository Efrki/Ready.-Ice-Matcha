// Пакет db вшивает goose-миграции в бинарник: серверу не нужны
// файлы на диске, чтобы привести схему БД в актуальное состояние.
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
