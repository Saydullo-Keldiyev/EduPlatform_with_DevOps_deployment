// Package db migratsiyalarni binary ichiga joylaydi (goose bilan ishlatiladi).
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
