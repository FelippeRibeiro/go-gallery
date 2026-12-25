package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"github.com/FelippeRibeiro/go-gallery/internal/db"
)

const dirMigrations = "db/schema"

// chaveLock identifica o advisory lock das migrations (valor arbitrário e fixo).
const chaveLock = 727274001

const schemaMigrationSQL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    id BIGSERIAL PRIMARY KEY,
    filename TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);
`

func main() {
	if len(os.Args) != 2 {
		log.Fatal("Uso: migrations <up|reset>")
	}

	comandos := map[string]func(context.Context, *sql.Conn) error{
		"up": func(ctx context.Context, conn *sql.Conn) error {
			return up(ctx, conn, dirMigrations)
		},
		"reset": reset,
	}
	comando, ok := comandos[os.Args[1]]
	if !ok {
		log.Fatalf("Comando inválido: %v (use up ou reset)", os.Args[1])
	}
	if err := executar(context.Background(), comando); err != nil {
		log.Fatalf("Erro: %v", err)
	}
}

// executar abre a conexão e roda o comando sob um advisory lock, para que duas
// instâncias subindo ao mesmo tempo não apliquem a mesma migration. O lock é da
// sessão: tudo roda na mesma conexão e ele é liberado mesmo se o processo morrer.
func executar(ctx context.Context, comando func(context.Context, *sql.Conn) error) (err error) {
	_, pool, err := db.NewConn()
	if err != nil {
		return err
	}
	defer pool.Close()

	conn, err := pool.Conn(ctx)
	if err != nil {
		return fmt.Errorf("obter conexão: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", chaveLock); err != nil {
		return fmt.Errorf("obter lock das migrations: %w", err)
	}
	defer func() {
		if _, errLock := conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", chaveLock); errLock != nil {
			err = errors.Join(err, fmt.Errorf("liberar lock das migrations: %w", errLock))
		}
	}()

	return comando(ctx, conn)
}

// up aplica, em ordem alfabética, as migrations ainda não registradas.
func up(ctx context.Context, conn *sql.Conn, dir string) error {
	if _, err := conn.ExecContext(ctx, schemaMigrationSQL); err != nil {
		return fmt.Errorf("criar tabela schema_migrations: %w", err)
	}

	arquivos, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		return fmt.Errorf("listar migrations: %w", err)
	}
	if len(arquivos) == 0 {
		return fmt.Errorf("nenhuma migration encontrada em %s", dir)
	}
	sort.Strings(arquivos)

	aplicadas := 0
	for _, arquivo := range arquivos {
		nome := filepath.Base(arquivo)
		var existe bool
		err := conn.QueryRowContext(ctx,
			"SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE filename = $1)", nome).Scan(&existe)
		if err != nil {
			return fmt.Errorf("verificar migration %s: %w", nome, err)
		}
		if existe {
			continue
		}
		if err := aplicar(ctx, conn, arquivo, nome); err != nil {
			return fmt.Errorf("migration %s: %w", nome, err)
		}
		fmt.Println("Migration aplicada:", nome)
		aplicadas++
	}
	fmt.Printf("Migrations: %d aplicada(s), %d já registrada(s)\n", aplicadas, len(arquivos)-aplicadas)
	return nil
}

// aplicar executa a migration e a registra na mesma transação: ou as duas coisas
// acontecem, ou nenhuma.
func aplicar(ctx context.Context, conn *sql.Conn, arquivo, nome string) error {
	conteudo, err := os.ReadFile(arquivo)
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("iniciar transação: %w", err)
	}
	defer tx.Rollback() // sem efeito após o Commit

	if _, err := tx.ExecContext(ctx, string(conteudo)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (filename) VALUES ($1)", nome); err != nil {
		return fmt.Errorf("registrar: %w", err)
	}
	return tx.Commit()
}

// reset apaga TODAS as tabelas do schema public.
func reset(ctx context.Context, conn *sql.Conn) error {
	tabelas, err := listarTabelas(ctx, conn)
	if err != nil {
		return fmt.Errorf("listar tabelas: %w", err)
	}
	if len(tabelas) == 0 {
		fmt.Println("Nenhuma tabela encontrada")
		return nil
	}

	fmt.Println("Tabelas encontradas:", tabelas)
	for _, tabela := range tabelas {
		if _, err := conn.ExecContext(ctx, fmt.Sprintf(`DROP TABLE IF EXISTS public.%q CASCADE`, tabela)); err != nil {
			return fmt.Errorf("deletar tabela %s: %w", tabela, err)
		}
		fmt.Printf("Tabela %s deletada\n", tabela)
	}
	return nil
}

func listarTabelas(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SELECT tablename FROM pg_tables WHERE schemaname = 'public'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tabelas []string
	for rows.Next() {
		var nome string
		if err := rows.Scan(&nome); err != nil {
			return nil, err
		}
		tabelas = append(tabelas, nome)
	}
	return tabelas, rows.Err()
}
