package catalog

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
)

func Open(ctx context.Context) (*pgxpool.Pool, error) {
	password, err := os.ReadFile(".secrets/postgres_password")
	if err != nil {
		return nil, err
	}
	host, port := "127.0.0.1", "5432"
	if os.Getenv("HOMEPILOT_ISOLATED") == "1" {
		port = "25432"
	} else if os.Getenv("HOMEPILOT_COMPOSE") == "1" {
		host = "postgres"
	}
	cfg, err := pgxpool.ParseConfig("host=" + host + " port=" + port + " user=homepilot dbname=homepilot sslmode=disable connect_timeout=5")
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.Password = strings.TrimSpace(string(password))
	return pgxpool.NewWithConfig(ctx, cfg)
}
