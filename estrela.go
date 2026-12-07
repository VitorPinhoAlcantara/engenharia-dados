package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
)

//go:embed sql/estrela.sql
var ddlEstrela string

const (
	bancoEstrela = "dw_universidade"
	usuarioETL   = "etl"
)

const permissoesFonte = `
GRANT CONNECT ON DATABASE universidade TO etl;
GRANT USAGE ON SCHEMA universidade TO etl;
GRANT SELECT ON ALL TABLES IN SCHEMA universidade TO etl;
`

const permissoesEstrela = `
REVOKE CONNECT ON DATABASE dw_universidade FROM PUBLIC;
GRANT CONNECT ON DATABASE dw_universidade TO etl;
GRANT USAGE ON SCHEMA estrela TO etl;
GRANT SELECT, INSERT, UPDATE, DELETE, TRUNCATE ON ALL TABLES IN SCHEMA estrela TO etl;
GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA estrela TO etl;
`

func criarEstrela(ctx context.Context, conn *pgx.Conn) error {
	senha := os.Getenv("ETL_PASSWORD")
	if senha == "" {
		return errors.New("preencha ETL_PASSWORD no arquivo .env com a senha do usuário etl")
	}

	var existe bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", bancoEstrela).Scan(&existe); err != nil {
		return err
	}
	if !existe {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+bancoEstrela); err != nil {
			return err
		}
	}

	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", usuarioETL).Scan(&existe); err != nil {
		return err
	}
	modelo := "CREATE ROLE %I LOGIN PASSWORD %L"
	if existe {
		modelo = "ALTER ROLE %I LOGIN PASSWORD %L"
	}
	var comando string
	if err := conn.QueryRow(ctx, "SELECT format($1::text, $2::text, $3::text)", modelo, usuarioETL, senha).Scan(&comando); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, comando); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, permissoesFonte); err != nil {
		return err
	}

	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return err
	}
	cfg.Database = bancoEstrela
	dw, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer dw.Close(ctx)
	if _, err := dw.Exec(ctx, ddlEstrela+permissoesEstrela); err != nil {
		return err
	}
	fmt.Printf("Banco %s com o esquema estrela vazio e usuário %s criados.\n", bancoEstrela, usuarioETL)
	return nil
}
