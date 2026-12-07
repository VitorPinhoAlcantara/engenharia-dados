package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type campo struct{ nome, tipo string }

var (
	camposUsuario = []campo{
		{"cpf", "long"}, {"nome", "texto"}, {"data_nascimento", "data"}, {"email", "lista"},
		{"telefone", "lista"}, {"login", "texto"}, {"senha", "texto"},
	}
	camposEstudante = []campo{{"mc", "int"}, {"ano_ingresso", "int"}}
	camposCurso     = []campo{{"nome", "texto"}, {"grau", "texto"}, {"turno", "texto"}, {"campus", "texto"}, {"nivel", "texto"}}
	camposVinculo   = []campo{{"curso", "int"}, {"data_entrada", "data"}, {"status", "texto"}, {"data_saida", "data"}}
)

var dicas = map[string]string{
	"long": "número", "int": "número inteiro", "double": "número", "data": "AAAA-MM-DD", "lista": "valores separados por vírgula", "texto": "texto",
}

var errNaoEncontrado = errors.New("registro não encontrado")

func converter(tipo, s string) (any, error) {
	switch tipo {
	case "int":
		n, err := strconv.ParseInt(s, 10, 32)
		return int32(n), err
	case "long":
		return strconv.ParseInt(s, 10, 64)
	case "double":
		return strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	case "data":
		return time.Parse("2006-01-02", s)
	case "lista":
		var l bson.A
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				l = append(l, p)
			}
		}
		return l, nil
	}
	return s, nil
}

func lerValor(c campo, prompt string) (any, bool, error) {
	s := ler(prompt)
	switch {
	case s == "":
		return nil, false, nil
	case strings.EqualFold(s, "null"):
		return nil, true, nil
	}
	v, err := converter(c.tipo, s)
	if err != nil {
		return nil, false, fmt.Errorf("valor inválido para %s: %q", c.nome, s)
	}
	return v, true, nil
}

func lerNovo(campos []campo) (bson.D, error) {
	d := bson.D{}
	for _, c := range campos {
		v, _, err := lerValor(c, fmt.Sprintf("%s (%s): ", c.nome, dicas[c.tipo]))
		if err != nil {
			return nil, err
		}
		d = append(d, bson.E{Key: c.nome, Value: v})
	}
	return d, nil
}

func lerAlteracoes(campos []campo, atual bson.M, prefixo string) (bson.D, error) {
	fmt.Println("Enter mantém o valor atual, null apaga o valor.")
	set := bson.D{}
	for _, c := range campos {
		v, mudou, err := lerValor(c, fmt.Sprintf("%s [%s]: ", c.nome, mostrar(atual[c.nome])))
		if err != nil {
			return nil, err
		}
		if mudou {
			set = append(set, bson.E{Key: prefixo + c.nome, Value: v})
		}
	}
	if len(set) == 0 {
		return nil, errors.New("nenhum campo alterado")
	}
	return set, nil
}

func mostrar(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bson.DateTime:
		return x.Time().UTC().Format("2006-01-02")
	}
	return fmt.Sprint(v)
}

func lerInt(nome string) (int32, error) {
	v, err := converter("int", ler(nome+": "))
	if err != nil {
		return 0, fmt.Errorf("%s deve ser um número inteiro", nome)
	}
	return v.(int32), nil
}

func datasLegiveis(v any) any {
	switch x := v.(type) {
	case bson.DateTime:
		return mostrar(x)
	case bson.D:
		for i := range x {
			x[i].Value = datasLegiveis(x[i].Value)
		}
	case bson.A:
		for i := range x {
			x[i] = datasLegiveis(x[i])
		}
	}
	return v
}

func imprimir(ctx context.Context, cur *mongo.Cursor, err error) error {
	if err != nil {
		return err
	}
	var docs []bson.D
	if err := cur.All(ctx, &docs); err != nil {
		return err
	}
	for _, d := range docs {
		j, err := bson.MarshalExtJSONIndent(datasLegiveis(d), false, false, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(j))
	}
	fmt.Printf("(%d documentos)\n", len(docs))
	return nil
}

func mostrarDocs(ctx context.Context, rotulo string, col *mongo.Collection, filtro any) error {
	fmt.Println(rotulo)
	cur, err := col.Find(ctx, filtro, options.Find().SetProjection(bson.D{{Key: "_id", Value: 0}}))
	return imprimir(ctx, cur, err)
}

func buscar(ctx context.Context, col *mongo.Collection, filtro bson.D) (bson.M, error) {
	var m bson.M
	err := col.FindOne(ctx, filtro).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errNaoEncontrado
	}
	return m, err
}

func buscarSub(ctx context.Context, col *mongo.Collection, pipeline mongo.Pipeline) (bson.M, error) {
	cur, err := col.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	var r []bson.M
	if err := cur.All(ctx, &r); err != nil {
		return nil, err
	}
	if len(r) == 0 {
		return nil, errNaoEncontrado
	}
	return r[0], nil
}

func proximoId(ctx context.Context, col *mongo.Collection, pipeline mongo.Pipeline) (int32, error) {
	m, err := buscarSub(ctx, col, append(pipeline, bson.D{{Key: "$group", Value: bson.M{"_id": nil, "max": bson.M{"$max": "$id"}}}}))
	if errors.Is(err, errNaoEncontrado) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	n, _ := m["max"].(int32)
	return n + 1, nil
}

func cursoExiste(ctx context.Context, db *mongo.Database, id any) error {
	if id == nil {
		return nil
	}
	n, err := db.Collection("curso").CountDocuments(ctx, bson.D{{Key: "id_curso", Value: id}})
	if err == nil && n == 0 {
		err = fmt.Errorf("curso %v não existe (integridade referencial)", id)
	}
	return err
}

type operacoes struct {
	inserir, listar, atualizar, remover func(context.Context, *mongo.Database) error
}

func menuMongo(ctx context.Context, db *mongo.Database) {
	nomes := []string{"usuario", "estudante", "vinculo", "curso"}
	ops := map[string]operacoes{
		"usuario":   {inserirUsuario, listarUsuarios, atualizarUsuario, removerUsuario},
		"estudante": {inserirEstudante, listarEstudantes, atualizarEstudante, removerEstudante},
		"vinculo":   {inserirVinculo, listarVinculos, atualizarVinculo, removerVinculo},
		"curso":     {inserirCurso, listarCursos, atualizarCurso, removerCurso},
	}
	for {
		fmt.Println("\nColeções (MongoDB):")
		for i, n := range nomes {
			fmt.Printf("  %d) %s\n", i+1, n)
		}
		fmt.Println("  0) Sair")
		n, err := strconv.Atoi(ler("> "))
		if err != nil || n < 0 || n > len(nomes) {
			continue
		}
		if n == 0 {
			return
		}
		o := ops[nomes[n-1]]

		fmt.Printf("\n%s: 1) Inserir  2) Listar  3) Atualizar  4) Remover  0) Voltar\n", nomes[n-1])
		switch ler("> ") {
		case "1":
			err = o.inserir(ctx, db)
		case "2":
			err = o.listar(ctx, db)
		case "3":
			err = o.atualizar(ctx, db)
		case "4":
			err = o.remover(ctx, db)
		default:
			continue
		}
		if err != nil {
			fmt.Println("Erro:", mensagemMongo(err))
		}
	}
}

func listarCursos(ctx context.Context, db *mongo.Database) error {
	cur, err := db.Collection("curso").Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "id_curso", Value: 1}}).SetProjection(bson.D{{Key: "_id", Value: 0}}))
	return imprimir(ctx, cur, err)
}

func inserirCurso(ctx context.Context, db *mongo.Database) error {
	col := db.Collection("curso")
	id, err := proximoId(ctx, col, mongo.Pipeline{{{Key: "$project", Value: bson.M{"id": "$id_curso"}}}})
	if err != nil {
		return err
	}
	fmt.Printf("Novo curso, id_curso %d. Deixe em branco para null.\n", id)
	d, err := lerNovo(camposCurso)
	if err != nil {
		return err
	}
	if _, err = col.InsertOne(ctx, append(bson.D{{Key: "id_curso", Value: id}}, d...)); err != nil {
		return err
	}
	return mostrarDocs(ctx, "Documento inserido, como ficou no banco:", col, bson.D{{Key: "id_curso", Value: id}})
}

func atualizarCurso(ctx context.Context, db *mongo.Database) error {
	id, err := lerInt("id_curso")
	if err != nil {
		return err
	}
	col := db.Collection("curso")
	atual, err := buscar(ctx, col, bson.D{{Key: "id_curso", Value: id}})
	if err != nil {
		return err
	}
	set, err := lerAlteracoes(camposCurso, atual, "")
	if err != nil {
		return err
	}
	filtro := bson.D{{Key: "id_curso", Value: id}}
	if err := mostrarDocs(ctx, "Antes:", col, filtro); err != nil {
		return err
	}
	if _, err = col.UpdateOne(ctx, filtro, bson.D{{Key: "$set", Value: set}}); err != nil {
		return err
	}
	return mostrarDocs(ctx, "Depois, como ficou no banco:", col, filtro)
}

func removerCurso(ctx context.Context, db *mongo.Database) error {
	id, err := lerInt("id_curso")
	if err != nil {
		return err
	}
	r, err := db.Collection("curso").DeleteOne(ctx, bson.D{{Key: "id_curso", Value: id}})
	if err != nil {
		return err
	}
	if r.DeletedCount == 0 {
		return errNaoEncontrado
	}
	u, err := db.Collection("estudante").UpdateMany(ctx,
		bson.D{{Key: "vinculos.curso", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "vinculos.$[v].curso", Value: nil}}}},
		options.UpdateMany().SetArrayFilters([]any{bson.D{{Key: "v.curso", Value: id}}}))
	if err != nil {
		return err
	}
	fmt.Printf("Curso removido. Estudantes com vínculo ajustado para curso null (ON DELETE SET NULL): %d\n", u.ModifiedCount)
	return mostrarDocs(ctx, "Busca pelo id_curso no banco:", db.Collection("curso"), bson.D{{Key: "id_curso", Value: id}})
}

func listarEstudantes(ctx context.Context, db *mongo.Database) error {
	cur, err := db.Collection("estudante").Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "mat_estudante", Value: 1}}).SetProjection(bson.D{{Key: "_id", Value: 0}}))
	return imprimir(ctx, cur, err)
}

func inserirEstudante(ctx context.Context, db *mongo.Database) error {
	mat := ler("mat_estudante: ")
	d, err := lerNovo(camposEstudante)
	if err != nil {
		return err
	}
	var usuario any
	if strings.EqualFold(ler("Informar os dados de usuário agora? (s/N): "), "s") {
		if usuario, err = lerNovo(camposUsuario); err != nil {
			return err
		}
	}
	doc := append(bson.D{{Key: "mat_estudante", Value: mat}, {Key: "usuario", Value: usuario}}, d...)
	col := db.Collection("estudante")
	if _, err = col.InsertOne(ctx, append(doc, bson.E{Key: "vinculos", Value: bson.A{}})); err != nil {
		return err
	}
	return mostrarDocs(ctx, "Documento inserido, como ficou no banco:", col, bson.D{{Key: "mat_estudante", Value: mat}})
}

func atualizarEstudante(ctx context.Context, db *mongo.Database) error {
	mat := ler("mat_estudante: ")
	col := db.Collection("estudante")
	atual, err := buscar(ctx, col, bson.D{{Key: "mat_estudante", Value: mat}})
	if err != nil {
		return err
	}
	set, err := lerAlteracoes(camposEstudante, atual, "")
	if err != nil {
		return err
	}
	filtro := bson.D{{Key: "mat_estudante", Value: mat}}
	if err := mostrarDocs(ctx, "Antes:", col, filtro); err != nil {
		return err
	}
	if _, err = col.UpdateOne(ctx, filtro, bson.D{{Key: "$set", Value: set}}); err != nil {
		return err
	}
	return mostrarDocs(ctx, "Depois, como ficou no banco:", col, filtro)
}

func removerEstudante(ctx context.Context, db *mongo.Database) error {
	mat := ler("mat_estudante: ")
	n, err := db.Collection("projeto").CountDocuments(ctx, bson.D{{Key: "planos.mat_estudante", Value: mat}})
	if err != nil {
		return err
	}
	if n > 0 {
		return errors.New("o estudante tem plano de trabalho em projeto (no PostgreSQL a remoção também falha, porque mat_estudante faz parte da chave de plano)")
	}
	r, err := db.Collection("estudante").DeleteOne(ctx, bson.D{{Key: "mat_estudante", Value: mat}})
	if err != nil {
		return err
	}
	if r.DeletedCount == 0 {
		return errNaoEncontrado
	}
	u, err := db.Collection("turma").UpdateMany(ctx,
		bson.D{{Key: "matriculas.mat_estudante", Value: mat}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "matriculas", Value: bson.D{{Key: "mat_estudante", Value: mat}}}}}})
	if err != nil {
		return err
	}
	fmt.Printf("Estudante removido junto com seus vínculos. Turmas de onde a matrícula saiu (ON DELETE CASCADE de cursa): %d\n", u.ModifiedCount)
	return mostrarDocs(ctx, "Busca pela mat_estudante no banco:", db.Collection("estudante"), bson.D{{Key: "mat_estudante", Value: mat}})
}

func listarUsuarios(ctx context.Context, db *mongo.Database) error {
	projecao := func(t, mat string) bson.D {
		return bson.D{{Key: "$project", Value: bson.D{{Key: "_id", Value: 0}, {Key: "tipo", Value: bson.M{"$literal": t}}, {Key: "matricula", Value: mat}, {Key: "usuario", Value: 1}}}}
	}
	comUsuario := bson.D{{Key: "$match", Value: bson.M{"usuario": bson.M{"$ne": nil}}}}
	cur, err := db.Collection("estudante").Aggregate(ctx, mongo.Pipeline{
		comUsuario, projecao("estudante", "$mat_estudante"),
		{{Key: "$unionWith", Value: bson.M{"coll": "professor", "pipeline": mongo.Pipeline{comUsuario, projecao("professor", "$mat_professor")}}}},
		{{Key: "$sort", Value: bson.D{{Key: "usuario.cpf", Value: 1}, {Key: "tipo", Value: 1}}}},
	})
	return imprimir(ctx, cur, err)
}

func inserirUsuario(ctx context.Context, db *mongo.Database) error {
	fmt.Println("O usuário fica embutido em um estudante ou professor que ainda não tenha usuário.")
	mat := ler("matrícula do estudante ou professor: ")
	col, campoMat := db.Collection("estudante"), "mat_estudante"
	atual, err := buscar(ctx, col, bson.D{{Key: campoMat, Value: mat}})
	if errors.Is(err, errNaoEncontrado) {
		col, campoMat = db.Collection("professor"), "mat_professor"
		atual, err = buscar(ctx, col, bson.D{{Key: campoMat, Value: mat}})
	}
	if err != nil {
		return err
	}
	if atual["usuario"] != nil {
		return errors.New("essa matrícula já tem usuário, use a opção de atualizar")
	}
	u, err := lerNovo(camposUsuario)
	if err != nil {
		return err
	}
	if _, err = col.UpdateOne(ctx, bson.D{{Key: campoMat, Value: mat}}, bson.D{{Key: "$set", Value: bson.D{{Key: "usuario", Value: u}}}}); err != nil {
		return err
	}
	return mostrarDocs(ctx, "Usuário inserido, como ficou o "+col.Name()+" no banco:", col, bson.D{{Key: campoMat, Value: mat}})
}

func lerCpf() (int64, error) {
	v, err := converter("long", ler("cpf: "))
	if err != nil {
		return 0, errors.New("cpf deve ser numérico")
	}
	return v.(int64), nil
}

func atualizarUsuario(ctx context.Context, db *mongo.Database) error {
	cpf, err := lerCpf()
	if err != nil {
		return err
	}
	filtro := bson.D{{Key: "usuario.cpf", Value: cpf}}
	sub := mongo.Pipeline{{{Key: "$match", Value: filtro}}, {{Key: "$replaceWith", Value: "$usuario"}}}
	atual, err := buscarSub(ctx, db.Collection("estudante"), sub)
	if errors.Is(err, errNaoEncontrado) {
		atual, err = buscarSub(ctx, db.Collection("professor"), sub)
	}
	if err != nil {
		return err
	}
	set, err := lerAlteracoes(camposUsuario[1:], atual, "usuario.")
	if err != nil {
		return err
	}
	for _, nome := range []string{"estudante", "professor"} {
		col := db.Collection(nome)
		n, err := col.CountDocuments(ctx, filtro)
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		if err := mostrarDocs(ctx, nome+", antes:", col, filtro); err != nil {
			return err
		}
		if _, err := col.UpdateMany(ctx, filtro, bson.D{{Key: "$set", Value: set}}); err != nil {
			return err
		}
		if err := mostrarDocs(ctx, nome+", depois, como ficou no banco:", col, filtro); err != nil {
			return err
		}
	}
	return nil
}

func removerUsuario(ctx context.Context, db *mongo.Database) error {
	cpf, err := lerCpf()
	if err != nil {
		return err
	}
	total := int64(0)
	for _, nome := range []string{"estudante", "professor"} {
		col := db.Collection(nome)
		var afetados []struct {
			ID bson.ObjectID `bson:"_id"`
		}
		cur, err := col.Find(ctx, bson.D{{Key: "usuario.cpf", Value: cpf}}, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
		if err != nil {
			return err
		}
		if err := cur.All(ctx, &afetados); err != nil {
			return err
		}
		if len(afetados) == 0 {
			continue
		}
		ids := bson.A{}
		for _, a := range afetados {
			ids = append(ids, a.ID)
		}
		r, err := col.UpdateMany(ctx, bson.D{{Key: "usuario.cpf", Value: cpf}}, bson.D{{Key: "$set", Value: bson.D{{Key: "usuario", Value: nil}}}})
		if err != nil {
			return err
		}
		total += r.ModifiedCount
		rotulo := fmt.Sprintf("%s: usuário removido de %d documento(s) (ON DELETE SET NULL), como ficou no banco:", nome, r.ModifiedCount)
		if err := mostrarDocs(ctx, rotulo, col, bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}); err != nil {
			return err
		}
	}
	if total == 0 {
		return errNaoEncontrado
	}
	return nil
}

func listarVinculos(ctx context.Context, db *mongo.Database) error {
	return vinculos(ctx, db, bson.D{})
}

func vinculos(ctx context.Context, db *mongo.Database, filtro bson.D) error {
	cur, err := db.Collection("estudante").Aggregate(ctx, mongo.Pipeline{
		{{Key: "$unwind", Value: "$vinculos"}},
		{{Key: "$match", Value: filtro}},
		{{Key: "$project", Value: bson.D{{Key: "_id", Value: 0}, {Key: "mat_estudante", Value: 1}, {Key: "vinculo", Value: "$vinculos"}}}},
		{{Key: "$sort", Value: bson.D{{Key: "vinculo.id_vinculo", Value: 1}}}},
	})
	return imprimir(ctx, cur, err)
}

func inserirVinculo(ctx context.Context, db *mongo.Database) error {
	col := db.Collection("estudante")
	mat := ler("mat_estudante: ")
	if _, err := buscar(ctx, col, bson.D{{Key: "mat_estudante", Value: mat}}); err != nil {
		return fmt.Errorf("estudante %s: %w", mat, err)
	}
	id, err := proximoId(ctx, col, mongo.Pipeline{
		{{Key: "$unwind", Value: "$vinculos"}},
		{{Key: "$project", Value: bson.M{"id": "$vinculos.id_vinculo"}}},
	})
	if err != nil {
		return err
	}
	fmt.Printf("Novo vínculo, id_vinculo %d. Deixe em branco para null.\n", id)
	d, err := lerNovo(camposVinculo)
	if err != nil {
		return err
	}
	if err := cursoExiste(ctx, db, d[0].Value); err != nil {
		return err
	}
	novo := append(bson.D{{Key: "id_vinculo", Value: id}}, d...)
	if _, err = col.UpdateOne(ctx, bson.D{{Key: "mat_estudante", Value: mat}}, bson.D{{Key: "$push", Value: bson.D{{Key: "vinculos", Value: novo}}}}); err != nil {
		return err
	}
	fmt.Println("Vínculo inserido, como ficou no banco:")
	return vinculos(ctx, db, bson.D{{Key: "vinculos.id_vinculo", Value: id}})
}

func atualizarVinculo(ctx context.Context, db *mongo.Database) error {
	id, err := lerInt("id_vinculo")
	if err != nil {
		return err
	}
	col := db.Collection("estudante")
	filtro := bson.D{{Key: "vinculos.id_vinculo", Value: id}}
	atual, err := buscarSub(ctx, col, mongo.Pipeline{
		{{Key: "$match", Value: filtro}},
		{{Key: "$unwind", Value: "$vinculos"}},
		{{Key: "$match", Value: filtro}},
		{{Key: "$replaceWith", Value: "$vinculos"}},
	})
	if err != nil {
		return err
	}
	set, err := lerAlteracoes(camposVinculo, atual, "vinculos.$.")
	if err != nil {
		return err
	}
	for _, e := range set {
		if e.Key == "vinculos.$.curso" {
			if err := cursoExiste(ctx, db, e.Value); err != nil {
				return err
			}
		}
	}
	fmt.Println("Antes:")
	if err := vinculos(ctx, db, filtro); err != nil {
		return err
	}
	if _, err = col.UpdateOne(ctx, filtro, bson.D{{Key: "$set", Value: set}}); err != nil {
		return err
	}
	fmt.Println("Depois, como ficou no banco:")
	return vinculos(ctx, db, filtro)
}

func removerVinculo(ctx context.Context, db *mongo.Database) error {
	id, err := lerInt("id_vinculo")
	if err != nil {
		return err
	}
	r, err := db.Collection("estudante").UpdateOne(ctx,
		bson.D{{Key: "vinculos.id_vinculo", Value: id}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "vinculos", Value: bson.D{{Key: "id_vinculo", Value: id}}}}}})
	if err != nil {
		return err
	}
	if r.ModifiedCount == 0 {
		return errNaoEncontrado
	}
	fmt.Println("Vínculo removido. Busca pelo id_vinculo no banco:")
	return vinculos(ctx, db, bson.D{{Key: "vinculos.id_vinculo", Value: id}})
}
