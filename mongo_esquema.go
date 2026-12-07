package main

import (
	"context"
	"errors"
	"net/url"
	"os"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const bancoMongo = "universidade"

func conectarMongo(ctx context.Context) (*mongo.Client, *mongo.Database) {
	host, usuario, senha := os.Getenv("MONGO_HOST"), os.Getenv("MONGO_USER"), os.Getenv("MONGO_PASSWORD")
	if host == "" || usuario == "" || senha == "" {
		sair("Preencha MONGO_HOST, MONGO_USER e MONGO_PASSWORD no arquivo .env (veja o .env.example).", nil)
	}
	uri := url.URL{
		Scheme:   "mongodb",
		User:     url.UserPassword(usuario, senha),
		Host:     host + ":27017",
		Path:     "/",
		RawQuery: "authSource=admin",
	}
	cliente, err := mongo.Connect(options.Client().ApplyURI(uri.String()))
	if err != nil {
		sair("Falha ao conectar no MongoDB:", err)
	}
	if err := cliente.Ping(ctx, nil); err != nil {
		sair("Falha ao conectar no MongoDB:", err)
	}
	return cliente, cliente.Database(bancoMongo)
}

func mensagemMongo(err error) string {
	var we mongo.WriteException
	if errors.As(err, &we) && len(we.WriteErrors) > 0 {
		e := we.WriteErrors[0]
		if e.Details != nil {
			return e.Message + "\n" + e.Details.String()
		}
		return e.Message
	}
	return err.Error()
}

func texto(max int) bson.M {
	return bson.M{"bsonType": "string", "maxLength": max}
}

func tipo(t string) bson.M {
	return bson.M{"bsonType": t}
}

func nulo(m bson.M) bson.M {
	c := bson.M{}
	for k, v := range m {
		c[k] = v
	}
	c["bsonType"] = bson.A{m["bsonType"], "null"}
	return c
}

func enum(valores ...any) bson.M {
	return bson.M{"enum": valores}
}

func lista(itens bson.M) bson.M {
	return bson.M{"bsonType": "array", "items": itens}
}

func objeto(obrigatorios []string, props bson.M) bson.M {
	return bson.M{"bsonType": "object", "required": obrigatorios, "additionalProperties": false, "properties": props}
}

func documento(obrigatorios []string, props bson.M) bson.M {
	props["_id"] = tipo("objectId")
	return objeto(append([]string{"_id"}, obrigatorios...), props)
}

var esquemaUsuario = nulo(objeto([]string{"cpf", "nome"}, bson.M{
	"cpf":             bson.M{"bsonType": "long", "minimum": 0, "maximum": int64(9999999999999)},
	"nome":            texto(100),
	"data_nascimento": nulo(tipo("date")),
	"email":           nulo(lista(tipo("string"))),
	"telefone":        nulo(lista(tipo("string"))),
	"login":           nulo(texto(45)),
	"senha":           nulo(texto(32)),
}))

type indice struct {
	campos  bson.D
	parcial bson.M
}

type colecao struct {
	nome    string
	esquema bson.M
	indices []indice
}

func unico(campos ...string) indice {
	d := bson.D{}
	for _, c := range campos {
		d = append(d, bson.E{Key: c, Value: 1})
	}
	return indice{campos: d}
}

func unicoSeExiste(campos ...string) indice {
	i := unico(campos...)
	i.parcial = bson.M{campos[0]: bson.M{"$exists": true}}
	return i
}

func unicoSeTipo(campo, t string) indice {
	i := unico(campo)
	i.parcial = bson.M{campo: bson.M{"$type": t}}
	return i
}

var colecoes = []colecao{
	{"departamento", documento([]string{"cod_depto", "nome"}, bson.M{
		"cod_depto": texto(5),
		"nome":      texto(50),
		"chefe":     nulo(texto(7)),
		"orcamento": nulo(bson.M{"bsonType": "double", "minimum": 0, "exclusiveMinimum": true}),
		"comissal":  nulo(tipo("double")),
	}), []indice{unico("cod_depto")}},

	{"professor", documento([]string{"mat_professor"}, bson.M{
		"mat_professor":         texto(7),
		"usuario":               esquemaUsuario,
		"departamento":          nulo(texto(5)),
		"formacao":              enum("Graduação", "Especialização", "Mestrado", "Doutorado", nil),
		"data_admissao":         nulo(tipo("date")),
		"tipo_jornada_trabalho": enum("20h", "40h", "DE", nil),
		"salario":               nulo(tipo("double")),
	}), []indice{unico("mat_professor"), unicoSeTipo("usuario.cpf", "long"), unicoSeTipo("usuario.login", "string")}},

	{"estudante", documento([]string{"mat_estudante", "vinculos"}, bson.M{
		"mat_estudante": texto(7),
		"usuario":       esquemaUsuario,
		"mc":            nulo(bson.M{"bsonType": "int", "minimum": -99, "maximum": 99}),
		"ano_ingresso":  nulo(tipo("int")),
		"vinculos": lista(objeto([]string{"id_vinculo"}, bson.M{
			"id_vinculo":   tipo("int"),
			"curso":        nulo(tipo("int")),
			"data_entrada": nulo(tipo("date")),
			"status":       enum("Ativo", "Cancelada", "Formando", "Graduado", nil),
			"data_saida":   nulo(tipo("date")),
		})),
	}), []indice{unico("mat_estudante"), unicoSeTipo("usuario.cpf", "long"), unicoSeTipo("usuario.login", "string"), unicoSeExiste("vinculos.id_vinculo")}},

	{"curso", documento([]string{"id_curso", "nome", "turno"}, bson.M{
		"id_curso": tipo("int"),
		"nome":     texto(100),
		"grau":     enum("Bacharelado", "Licenciatura Plena", nil),
		"turno":    enum("Matutino", "Vespertino", "Noturno", "Turno Indefinido"),
		"campus":   nulo(texto(100)),
		"nivel":    enum("Graduação", "Mestrado", "Doutorado", "Lato", nil),
	}), []indice{unico("id_curso"), unico("nome", "turno", "campus", "nivel")}},

	{"disciplina", documento([]string{"cod_disc", "nome"}, bson.M{
		"cod_disc":          texto(8),
		"nome":              texto(40),
		"pre_req":           nulo(texto(8)),
		"creditos":          nulo(bson.M{"bsonType": "int", "minimum": 1, "maximum": 11}),
		"depto_responsavel": nulo(texto(5)),
	}), []indice{unico("cod_disc")}},

	{"semestre", documento([]string{"ano", "semestre"}, bson.M{
		"ano":         tipo("int"),
		"semestre":    tipo("int"),
		"data_inicio": nulo(tipo("date")),
		"data_fim":    nulo(tipo("date")),
	}), []indice{unico("ano", "semestre")}},

	{"sala", documento([]string{"id_sala"}, bson.M{
		"id_sala":   tipo("int"),
		"descricao": nulo(tipo("string")),
	}), []indice{unico("id_sala")}},

	{"horario", documento([]string{"id_horario", "dia", "slot"}, bson.M{
		"id_horario": tipo("int"),
		"dia":        texto(15),
		"slot":       tipo("int"),
	}), []indice{unico("id_horario")}},

	{"turma", documento([]string{"id_turma", "cod_disc", "professores", "matriculas", "alocacoes"}, bson.M{
		"id_turma":    tipo("int"),
		"cod_disc":    texto(8),
		"numero":      nulo(tipo("int")),
		"ano":         nulo(tipo("int")),
		"semestre":    nulo(tipo("int")),
		"professores": lista(texto(7)),
		"matriculas": lista(objeto([]string{"mat_estudante"}, bson.M{
			"mat_estudante": texto(7),
			"nota":          nulo(tipo("double")),
		})),
		"alocacoes": lista(objeto([]string{"id_horario"}, bson.M{
			"id_horario": tipo("int"),
			"id_sala":    nulo(tipo("int")),
		})),
	}), []indice{unico("id_turma"), unico("cod_disc", "numero", "semestre", "ano"), unicoSeExiste("alocacoes.id_horario", "alocacoes.id_sala")}},

	{"projeto", documento([]string{"id_projeto", "planos"}, bson.M{
		"id_projeto": tipo("int"),
		"descricao":  nulo(tipo("string")),
		"planos": lista(objeto([]string{"mat_estudante", "ano"}, bson.M{
			"mat_professor": nulo(texto(7)),
			"mat_estudante": texto(7),
			"ano":           tipo("int"),
		})),
	}), []indice{unico("id_projeto"), unicoSeExiste("planos.mat_estudante", "planos.ano")}},
}

func criarColecoes(ctx context.Context, db *mongo.Database) error {
	for _, c := range colecoes {
		opts := options.CreateCollection().SetValidator(bson.M{"$jsonSchema": c.esquema})
		if err := db.CreateCollection(ctx, c.nome, opts); err != nil {
			return err
		}
		for _, i := range c.indices {
			io := options.Index().SetUnique(true)
			if i.parcial != nil {
				io.SetPartialFilterExpression(i.parcial)
			}
			if _, err := db.Collection(c.nome).Indexes().CreateOne(ctx, mongo.IndexModel{Keys: i.campos, Options: io}); err != nil {
				return err
			}
		}
	}
	return nil
}
