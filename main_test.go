package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestConverter(t *testing.T) {
	casos := []struct {
		tipo, entrada, esperado string
		erro                    bool
	}{
		{"int", "2021", "2021", false},
		{"int", "abc", "", true},
		{"long", "22222222201", "22222222201", false},
		{"double", "7,5", "7.5", false},
		{"data", "1990-03-05", "1990-03-05 00:00:00 +0000 UTC", false},
		{"data", "05/03/1990", "", true},
		{"lista", "a@x.com, b@y.com,", "[a@x.com b@y.com]", false},
		{"texto", "Noturno", "Noturno", false},
	}
	for _, c := range casos {
		v, err := converter(c.tipo, c.entrada)
		if (err != nil) != c.erro {
			t.Errorf("converter(%s, %q): erro %v", c.tipo, c.entrada, err)
			continue
		}
		if !c.erro && fmt.Sprint(v) != c.esperado {
			t.Errorf("converter(%s, %q) = %v, esperado %s", c.tipo, c.entrada, v, c.esperado)
		}
	}
}

func TestCarregarEnv(t *testing.T) {
	t.Setenv("PGUSER", "")
	t.Setenv("PGPASSWORD", "")
	t.Setenv("PGHOST", "ja-definido")
	caminho := filepath.Join(t.TempDir(), ".env")
	conteudo := "# exemplo\r\nPGUSER = postgres\r\nPGPASSWORD=\"a=b!c\"\r\nPGHOST=outro\r\nlinha invalida\r\n"
	if err := os.WriteFile(caminho, []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	carregarEnv(caminho)
	for k, esperado := range map[string]string{"PGUSER": "postgres", "PGPASSWORD": "a=b!c", "PGHOST": "ja-definido"} {
		if v := os.Getenv(k); v != esperado {
			t.Errorf("%s = %q, esperado %q", k, v, esperado)
		}
	}
}

func TestGeradoresSQL(t *testing.T) {
	leciona := tabelas[3]
	professor := tabelas[1]

	casos := []struct{ obtido, esperado string }{
		{
			sqlInserir(leciona, leciona.colunas),
			"INSERT INTO universidade.leciona AS t (id_turma, mat_professor) VALUES ($1::text::int, $2::text::universidade.matricula) RETURNING row_to_json(t)",
		},
		{
			sqlAtualizar(professor, professor.colunas[5:7]),
			"UPDATE universidade.professor AS t SET tipo_jornada_trabalho = $1::text::universidade.tipo_jornada, salario = $2::text::float8 WHERE mat_professor = $3::text::universidade.matricula RETURNING row_to_json(t)",
		},
		{
			sqlRemover(leciona),
			"DELETE FROM universidade.leciona AS t WHERE id_turma = $1::text::int AND mat_professor = $2::text::universidade.matricula RETURNING row_to_json(t)",
		},
	}
	for _, c := range casos {
		if c.obtido != c.esperado {
			t.Errorf("\nobtido:   %s\nesperado: %s", c.obtido, c.esperado)
		}
	}
}

func TestDatasLegiveis(t *testing.T) {
	d := bson.D{
		{Key: "nasc", Value: bson.NewDateTimeFromTime(time.Date(1955, 4, 2, 0, 0, 0, 0, time.UTC))},
		{Key: "lista", Value: bson.A{bson.D{{Key: "ini", Value: bson.NewDateTimeFromTime(time.Date(2020, 1, 9, 0, 0, 0, 0, time.UTC))}}}},
	}
	j, err := bson.MarshalExtJSON(datasLegiveis(d), false, false)
	if err != nil {
		t.Fatal(err)
	}
	esperado := `{"nasc":"1955-04-02","lista":[{"ini":"2020-01-09"}]}`
	if string(j) != esperado {
		t.Fatalf("obtido %s", j)
	}
}
