package db

import (
	"database/sql"
	"fmt"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Limites do pool. O padrão do database/sql (conexões ilimitadas, só 2 ociosas)
// abre e fecha conexões a cada pico e pode esgotar o max_connections do Postgres
// (100 por padrão).
const (
	maxConexoes      = 25
	maxOciosas       = 10
	conexaoVidaMax   = 30 * time.Minute
	conexaoOciosaMax = 5 * time.Minute
)

var (
	globalQueries *Queries
	globalDB      *sql.DB
)

func Init() error {
	queries, conn, err := NewConn()
	if err != nil {
		return err
	}
	globalQueries, globalDB = queries, conn
	return nil
}

func GetQueries() *Queries {
	return globalQueries
}

func GetDB() *sql.DB {
	return globalDB
}

// NewConn abre um pool próprio; usado pelo Init e pelo runner de migrations.
func NewConn() (*Queries, *sql.DB, error) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:go-gallery@localhost:5432/gallery?sslmode=disable"
	}
	conn, err := sql.Open("pgx", dbURL)
	if err != nil {
		return nil, nil, fmt.Errorf("erro ao conectar ao banco de dados: %w", err)
	}
	conn.SetMaxOpenConns(maxConexoes)
	conn.SetMaxIdleConns(maxOciosas)
	conn.SetConnMaxLifetime(conexaoVidaMax)
	conn.SetConnMaxIdleTime(conexaoOciosaMax)
	if err = conn.Ping(); err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("erro ao pingar o banco de dados: %w", err)
	}
	return New(conn), conn, nil
}
