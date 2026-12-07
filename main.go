package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

//go:embed sql/universidade.sql
var script string

const dsn = "host=database-1.clko2maaw8fi.us-east-1.rds.amazonaws.com port=5432 dbname=universidade sslmode=require"

const ajusteSequencias = `
SELECT setval('universidade.seq_turma', (SELECT max(id_turma) FROM universidade.turma));
SELECT setval(pg_get_serial_sequence('universidade.curso', 'idcurso'), (SELECT max(idcurso) FROM universidade.curso));
SELECT setval(pg_get_serial_sequence('universidade.vinculo', 'idvinculo'), (SELECT max(idvinculo) FROM universidade.vinculo));
`

type coluna struct {
	nome  string
	tipo  string
	chave bool
}

type tabela struct {
	nome    string
	colunas []coluna
}

var tabelas = []tabela{
	{"usuario", []coluna{
		{"cpf", "universidade.tipo_cpf", true},
		{"nome", "varchar", false},
		{"data_nascimento", "date", false},
		{"email", "varchar[]", false},
		{"telefone", "varchar[]", false},
		{"login", "varchar", false},
		{"senha", "varchar", false},
	}},
	{"professor", []coluna{
		{"mat_professor", "universidade.matricula", true},
		{"cpf", "universidade.tipo_cpf", false},
		{"departamento", "varchar", false},
		{"formacao", "universidade.tipo_formacao", false},
		{"data_admissao", "date", false},
		{"tipo_jornada_trabalho", "universidade.tipo_jornada", false},
		{"salario", "float8", false},
	}},
	{"turma", []coluna{
		{"id_turma", "int", true},
		{"cod_disc", "varchar", false},
		{"numero", "int", false},
		{"ano", "smallint", false},
		{"semestre", "smallint", false},
	}},
	{"leciona", []coluna{
		{"id_turma", "int", true},
		{"mat_professor", "universidade.matricula", true},
	}},
}

var entrada = bufio.NewScanner(os.Stdin)

func carregarEnv(caminho string) {
	dados, err := os.ReadFile(caminho)
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(dados), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if os.Getenv(k) == "" {
			os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
}

func sair(msg string, err error) {
	if err != nil {
		msg += " " + err.Error()
	}
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func conectarPG(ctx context.Context) *pgx.Conn {
	if os.Getenv("PGUSER") == "" || os.Getenv("PGPASSWORD") == "" {
		sair("Preencha PGUSER e PGPASSWORD no arquivo .env (veja o .env.example).", nil)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		sair("Falha ao conectar no PostgreSQL:", err)
	}
	return conn
}

func main() {
	carregarEnv(".env")
	ctx := context.Background()
	comando := ""
	if len(os.Args) > 1 {
		comando = os.Args[1]
	}

	switch comando {
	case "":
		conn := conectarPG(ctx)
		defer conn.Close(ctx)
		menu(ctx, conn)
	case "carregar":
		conn := conectarPG(ctx)
		defer conn.Close(ctx)
		sql := strings.Replace(script, "DROP SCHEMA universidade CASCADE;", "DROP SCHEMA IF EXISTS universidade CASCADE;", 1)
		if _, err := conn.Exec(ctx, sql+ajusteSequencias); err != nil {
			sair("Falha ao carregar o script:", errors.New(mensagem(err)))
		}
		var temETL bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", usuarioETL).Scan(&temETL); err != nil {
			sair("Falha ao verificar o usuário etl:", err)
		}
		if temETL {
			if _, err := conn.Exec(ctx, permissoesFonte); err != nil {
				sair("Falha ao devolver a leitura ao usuário etl:", errors.New(mensagem(err)))
			}
		}
		fmt.Println("Esquema universidade criado e populado.")
	case "migrar":
		conn := conectarPG(ctx)
		defer conn.Close(ctx)
		cliente, db := conectarMongo(ctx)
		defer cliente.Disconnect(ctx)
		if err := migrar(ctx, conn, db); err != nil {
			sair("Falha na migração:", errors.New(mensagemMongo(err)))
		}
	case "mongo":
		cliente, db := conectarMongo(ctx)
		defer cliente.Disconnect(ctx)
		menuMongo(ctx, db)
	case "estrela":
		conn := conectarPG(ctx)
		defer conn.Close(ctx)
		if err := criarEstrela(ctx, conn); err != nil {
			sair("Falha ao criar o esquema estrela:", errors.New(mensagem(err)))
		}
	default:
		fmt.Println("Uso: go run . [carregar | migrar | mongo | estrela]")
		fmt.Println("  sem argumento  CRUD no PostgreSQL (parte 1)")
		fmt.Println("  carregar       recria o esquema universidade no PostgreSQL")
		fmt.Println("  migrar         recria o banco universidade no MongoDB a partir do PostgreSQL")
		fmt.Println("  mongo          CRUD no MongoDB (parte 2)")
		fmt.Println("  estrela        cria o banco dw_universidade com o esquema estrela vazio e o usuário etl (parte 3)")
	}
}

func ler(prompt string) string {
	fmt.Print(prompt)
	if !entrada.Scan() {
		os.Exit(0)
	}
	return strings.TrimSpace(entrada.Text())
}

func menu(ctx context.Context, conn *pgx.Conn) {
	for {
		fmt.Println("\nTabelas:")
		for i, t := range tabelas {
			fmt.Printf("  %d) %s\n", i+1, t.nome)
		}
		fmt.Println("  0) Sair")
		n, err := strconv.Atoi(ler("> "))
		if err != nil || n < 0 || n > len(tabelas) {
			continue
		}
		if n == 0 {
			return
		}
		t := tabelas[n-1]

		fmt.Printf("\n%s: 1) Inserir  2) Listar  3) Atualizar  4) Remover  0) Voltar\n", t.nome)
		switch ler("> ") {
		case "1":
			err = inserir(ctx, conn, t)
		case "2":
			err = listar(ctx, conn, t)
		case "3":
			err = atualizar(ctx, conn, t)
		case "4":
			err = remover(ctx, conn, t)
		default:
			continue
		}
		if err != nil {
			fmt.Println("Erro:", mensagem(err))
		}
	}
}

func mensagem(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Detail != "" {
			return pgErr.Message + " (" + pgErr.Detail + ")"
		}
		return pgErr.Message
	}
	return err.Error()
}

func chaves(t tabela) []coluna {
	var cs []coluna
	for _, c := range t.colunas {
		if c.chave {
			cs = append(cs, c)
		}
	}
	return cs
}

func nomes(cs []coluna, sufixo string) string {
	partes := make([]string, len(cs))
	for i, c := range cs {
		partes[i] = c.nome + sufixo
	}
	return strings.Join(partes, ", ")
}

func parametro(c coluna, i int) string {
	return fmt.Sprintf("$%d::text::%s", i, c.tipo)
}

func sqlWhere(cs []coluna, inicio int) string {
	partes := make([]string, len(cs))
	for i, c := range cs {
		partes[i] = c.nome + " = " + parametro(c, inicio+i)
	}
	return " WHERE " + strings.Join(partes, " AND ")
}

func sqlSelect(t tabela) string {
	return fmt.Sprintf("SELECT %s FROM universidade.%s", nomes(t.colunas, "::text"), t.nome)
}

func sqlInserir(t tabela, cs []coluna) string {
	params := make([]string, len(cs))
	for i, c := range cs {
		params[i] = parametro(c, i+1)
	}
	return fmt.Sprintf("INSERT INTO universidade.%s AS t (%s) VALUES (%s) RETURNING row_to_json(t)", t.nome, nomes(cs, ""), strings.Join(params, ", "))
}

func sqlAtualizar(t tabela, cs []coluna) string {
	sets := make([]string, len(cs))
	for i, c := range cs {
		sets[i] = c.nome + " = " + parametro(c, i+1)
	}
	return fmt.Sprintf("UPDATE universidade.%s AS t SET %s", t.nome, strings.Join(sets, ", ")) + sqlWhere(chaves(t), len(cs)+1) + " RETURNING row_to_json(t)"
}

func sqlRemover(t tabela) string {
	return "DELETE FROM universidade." + t.nome + " AS t" + sqlWhere(chaves(t), 1) + " RETURNING row_to_json(t)"
}

func sqlJSON(t tabela) string {
	return "SELECT row_to_json(t) FROM universidade." + t.nome + " AS t" + sqlWhere(chaves(t), 1)
}

func mostrarJSON(rotulo string, j []byte) {
	var b bytes.Buffer
	if json.Indent(&b, j, "", "  ") != nil {
		b.Reset()
		b.Write(j)
	}
	fmt.Printf("%s\n%s\n", rotulo, b.String())
}

func valor(v *string) string {
	if v == nil {
		return "NULL"
	}
	return *v
}

func linha(n int) ([]*string, []any) {
	vals := make([]*string, n)
	ptrs := make([]any, n)
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	return vals, ptrs
}

func listar(ctx context.Context, conn *pgx.Conn, t tabela) error {
	rows, err := conn.Query(ctx, sqlSelect(t)+" ORDER BY "+nomes(chaves(t), ""))
	if err != nil {
		return err
	}
	defer rows.Close()

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "\nuniversidade.%s\n", t.nome)
	for _, c := range t.colunas {
		fmt.Fprint(w, c.nome, "\t")
	}
	fmt.Fprintln(w)
	total := 0
	for rows.Next() {
		vals, ptrs := linha(len(t.colunas))
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		for _, v := range vals {
			fmt.Fprint(w, valor(v), "\t")
		}
		fmt.Fprintln(w)
		total++
	}
	fmt.Fprintf(w, "(%d linhas)\n", total)
	w.Flush()
	return rows.Err()
}

func lerChave(t tabela) []any {
	var args []any
	for _, c := range chaves(t) {
		args = append(args, ler(fmt.Sprintf("%s: ", c.nome)))
	}
	return args
}

func inserir(ctx context.Context, conn *pgx.Conn, t tabela) error {
	fmt.Println("Deixe em branco para não informar o campo. Listas no formato {a,b}.")
	var cs []coluna
	var args []any
	for _, c := range t.colunas {
		if v := ler(fmt.Sprintf("%s (%s): ", c.nome, c.tipo)); v != "" {
			cs = append(cs, c)
			args = append(args, v)
		}
	}
	if len(cs) == 0 {
		return errors.New("nenhum campo informado")
	}
	var j []byte
	if err := conn.QueryRow(ctx, sqlInserir(t, cs), args...).Scan(&j); err != nil {
		return err
	}
	mostrarJSON("Registro inserido, como ficou no banco:", j)
	return nil
}

func atualizar(ctx context.Context, conn *pgx.Conn, t tabela) error {
	fmt.Println("Informe a chave do registro a alterar.")
	chave := lerChave(t)
	atual, ptrs := linha(len(t.colunas))
	err := conn.QueryRow(ctx, sqlSelect(t)+sqlWhere(chaves(t), 1), chave...).Scan(ptrs...)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("registro não encontrado")
	}
	if err != nil {
		return err
	}

	fmt.Println("Enter mantém o valor atual, null apaga o valor.")
	var cs []coluna
	var args []any
	for i, c := range t.colunas {
		v := ler(fmt.Sprintf("%s [%s]: ", c.nome, valor(atual[i])))
		switch {
		case v == "":
		case strings.EqualFold(v, "null"):
			cs = append(cs, c)
			args = append(args, nil)
		default:
			cs = append(cs, c)
			args = append(args, v)
		}
	}
	if len(cs) == 0 {
		return errors.New("nenhum campo alterado")
	}
	var antes, depois []byte
	if err := conn.QueryRow(ctx, sqlJSON(t), chave...).Scan(&antes); err != nil {
		return err
	}
	if err := conn.QueryRow(ctx, sqlAtualizar(t, cs), append(args, chave...)...).Scan(&depois); err != nil {
		return err
	}
	mostrarJSON("Antes:", antes)
	mostrarJSON("Depois, como ficou no banco:", depois)
	return nil
}

func remover(ctx context.Context, conn *pgx.Conn, t tabela) error {
	fmt.Println("Informe a chave do registro a remover.")
	chave := lerChave(t)
	var j []byte
	err := conn.QueryRow(ctx, sqlRemover(t), chave...).Scan(&j)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("registro não encontrado")
	}
	if err != nil {
		return err
	}
	mostrarJSON("Registro removido:", j)
	err = conn.QueryRow(ctx, sqlJSON(t), chave...).Scan(&j)
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("o registro ainda aparece na busca pela chave: %v", err)
	}
	fmt.Println("Busca pela chave no banco: nenhum registro encontrado.")
	return nil
}
