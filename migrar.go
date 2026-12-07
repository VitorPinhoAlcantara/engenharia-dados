package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const colunasUsuario = "u.cpf::int8, u.nome, u.data_nascimento, u.email::text[], u.telefone::text[], u.login, u.senha"

func linhas(ctx context.Context, pg *pgx.Conn, sql string, fn func(v []any)) error {
	rows, err := pg.Query(ctx, sql)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := rows.Values()
		if err != nil {
			return err
		}
		fn(v)
	}
	return rows.Err()
}

func usuarioDoc(v []any) any {
	if v[0] == nil {
		return nil
	}
	return bson.D{
		{Key: "cpf", Value: v[0]}, {Key: "nome", Value: v[1]}, {Key: "data_nascimento", Value: v[2]},
		{Key: "email", Value: v[3]}, {Key: "telefone", Value: v[4]}, {Key: "login", Value: v[5]}, {Key: "senha", Value: v[6]},
	}
}

func agrupar(ctx context.Context, pg *pgx.Conn, sql string, item func(v []any) any) (map[any]bson.A, int, error) {
	grupos := map[any]bson.A{}
	orfaos := 0
	err := linhas(ctx, pg, sql, func(v []any) {
		if v[0] == nil {
			orfaos++
			return
		}
		grupos[v[0]] = append(grupos[v[0]], item(v[1:]))
	})
	return grupos, orfaos, err
}

func doGrupo(grupos map[any]bson.A, chave any) bson.A {
	if l, ok := grupos[chave]; ok {
		return l
	}
	return bson.A{}
}

type etapa struct {
	colecao string
	sql     string
	doc     func(v []any) bson.D
}

func migrar(ctx context.Context, pg *pgx.Conn, db *mongo.Database) error {
	vinculos, vincOrfaos, err := agrupar(ctx, pg,
		"SELECT mat_estudante::text, idvinculo, curso, data_entrada, status::text, data_saida FROM universidade.vinculo ORDER BY idvinculo",
		func(v []any) any {
			return bson.D{{Key: "id_vinculo", Value: v[0]}, {Key: "curso", Value: v[1]}, {Key: "data_entrada", Value: v[2]}, {Key: "status", Value: v[3]}, {Key: "data_saida", Value: v[4]}}
		})
	if err != nil {
		return err
	}
	professores, _, err := agrupar(ctx, pg,
		"SELECT id_turma, mat_professor::text FROM universidade.leciona ORDER BY 1, 2",
		func(v []any) any { return v[0] })
	if err != nil {
		return err
	}
	matriculas, _, err := agrupar(ctx, pg,
		"SELECT id_turma, mat_estudante::text, nota::text::float8 FROM universidade.cursa ORDER BY 1, 2",
		func(v []any) any { return bson.D{{Key: "mat_estudante", Value: v[0]}, {Key: "nota", Value: v[1]}} })
	if err != nil {
		return err
	}
	alocacoes, _, err := agrupar(ctx, pg,
		"SELECT id_turma, id_horario, id_sala FROM universidade.alocacao ORDER BY 1, 2",
		func(v []any) any { return bson.D{{Key: "id_horario", Value: v[0]}, {Key: "id_sala", Value: v[1]}} })
	if err != nil {
		return err
	}
	planos, planoOrfaos, err := agrupar(ctx, pg,
		"SELECT id_projeto, mat_professor::text, mat_estudante::text, ano FROM universidade.plano ORDER BY 1, 4, 3",
		func(v []any) any {
			return bson.D{{Key: "mat_professor", Value: v[0]}, {Key: "mat_estudante", Value: v[1]}, {Key: "ano", Value: v[2]}}
		})
	if err != nil {
		return err
	}

	etapas := []etapa{
		{"departamento", "SELECT cod_depto, nome, chefe::text, orcamento::text::float8, comissal FROM universidade.departamento ORDER BY 1",
			func(v []any) bson.D {
				return bson.D{{Key: "cod_depto", Value: v[0]}, {Key: "nome", Value: v[1]}, {Key: "chefe", Value: v[2]}, {Key: "orcamento", Value: v[3]}, {Key: "comissal", Value: v[4]}}
			}},
		{"professor", "SELECT p.mat_professor::text, " + colunasUsuario + ", p.departamento, p.formacao::text, p.data_admissao, p.tipo_jornada_trabalho::text, p.salario " +
			"FROM universidade.professor p LEFT JOIN universidade.usuario u ON u.cpf = p.cpf ORDER BY 1",
			func(v []any) bson.D {
				return bson.D{{Key: "mat_professor", Value: v[0]}, {Key: "usuario", Value: usuarioDoc(v[1:8])}, {Key: "departamento", Value: v[8]},
					{Key: "formacao", Value: v[9]}, {Key: "data_admissao", Value: v[10]}, {Key: "tipo_jornada_trabalho", Value: v[11]}, {Key: "salario", Value: v[12]}}
			}},
		{"estudante", "SELECT e.mat_estudante::text, " + colunasUsuario + ", e.mc::int, e.ano_ingresso " +
			"FROM universidade.estudante e LEFT JOIN universidade.usuario u ON u.cpf = e.cpf ORDER BY 1",
			func(v []any) bson.D {
				return bson.D{{Key: "mat_estudante", Value: v[0]}, {Key: "usuario", Value: usuarioDoc(v[1:8])}, {Key: "mc", Value: v[8]},
					{Key: "ano_ingresso", Value: v[9]}, {Key: "vinculos", Value: doGrupo(vinculos, v[0])}}
			}},
		{"curso", "SELECT idcurso, nome, grau::text, turno::text, campus, nivel::text FROM universidade.curso ORDER BY 1",
			func(v []any) bson.D {
				return bson.D{{Key: "id_curso", Value: v[0]}, {Key: "nome", Value: v[1]}, {Key: "grau", Value: v[2]}, {Key: "turno", Value: v[3]}, {Key: "campus", Value: v[4]}, {Key: "nivel", Value: v[5]}}
			}},
		{"disciplina", "SELECT cod_disc, nome, pre_req, creditos::int, depto_responsavel FROM universidade.disciplina ORDER BY 1",
			func(v []any) bson.D {
				return bson.D{{Key: "cod_disc", Value: v[0]}, {Key: "nome", Value: v[1]}, {Key: "pre_req", Value: v[2]}, {Key: "creditos", Value: v[3]}, {Key: "depto_responsavel", Value: v[4]}}
			}},
		{"semestre", "SELECT ano::int, semestre::int, data_inicio, data_fom FROM universidade.semestre ORDER BY 1, 2",
			func(v []any) bson.D {
				return bson.D{{Key: "ano", Value: v[0]}, {Key: "semestre", Value: v[1]}, {Key: "data_inicio", Value: v[2]}, {Key: "data_fim", Value: v[3]}}
			}},
		{"sala", "SELECT id_sala, descricao FROM universidade.sala ORDER BY 1",
			func(v []any) bson.D { return bson.D{{Key: "id_sala", Value: v[0]}, {Key: "descricao", Value: v[1]}} }},
		{"horario", "SELECT id_horario, dia, slot::int FROM universidade.horario ORDER BY 1",
			func(v []any) bson.D { return bson.D{{Key: "id_horario", Value: v[0]}, {Key: "dia", Value: v[1]}, {Key: "slot", Value: v[2]}} }},
		{"turma", "SELECT id_turma, cod_disc, numero, ano::int, semestre::int FROM universidade.turma ORDER BY 1",
			func(v []any) bson.D {
				return bson.D{{Key: "id_turma", Value: v[0]}, {Key: "cod_disc", Value: v[1]}, {Key: "numero", Value: v[2]}, {Key: "ano", Value: v[3]}, {Key: "semestre", Value: v[4]},
					{Key: "professores", Value: doGrupo(professores, v[0])}, {Key: "matriculas", Value: doGrupo(matriculas, v[0])}, {Key: "alocacoes", Value: doGrupo(alocacoes, v[0])}}
			}},
		{"projeto", "SELECT id_projeto, descricao FROM universidade.projeto ORDER BY 1",
			func(v []any) bson.D {
				return bson.D{{Key: "id_projeto", Value: v[0]}, {Key: "descricao", Value: v[1]}, {Key: "planos", Value: doGrupo(planos, v[0])}}
			}},
	}

	if err := db.Drop(ctx); err != nil {
		return err
	}
	if err := criarColecoes(ctx, db); err != nil {
		return err
	}
	for _, e := range etapas {
		var docs []any
		if err := linhas(ctx, pg, e.sql, func(v []any) { docs = append(docs, e.doc(v)) }); err != nil {
			return err
		}
		if len(docs) > 0 {
			if _, err := db.Collection(e.colecao).InsertMany(ctx, docs); err != nil {
				return fmt.Errorf("%s: %w", e.colecao, err)
			}
		}
		fmt.Printf("%-13s %d documentos\n", e.colecao, len(docs))
	}

	var semVinculo int
	err = pg.QueryRow(ctx, `SELECT count(*) FROM universidade.usuario u
		WHERE NOT EXISTS (SELECT 1 FROM universidade.professor p WHERE p.cpf = u.cpf)
		AND NOT EXISTS (SELECT 1 FROM universidade.estudante e WHERE e.cpf = u.cpf)`).Scan(&semVinculo)
	if err != nil {
		return err
	}
	for msg, n := range map[string]int{
		"usuários que não são professor nem estudante não foram migrados": semVinculo,
		"vínculos sem estudante não foram migrados":                        vincOrfaos,
		"planos sem projeto não foram migrados":                            planoOrfaos,
	} {
		if n > 0 {
			fmt.Printf("Aviso: %d %s\n", n, msg)
		}
	}
	return nil
}
