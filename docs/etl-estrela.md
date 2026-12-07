# Esquema estrela e regras do ETL

## Onde fica

O banco `dw_universidade` fica na mesma instância RDS do banco `universidade`, no esquema `estrela`. Ele é criado por `go run . estrela`, que também cria (ou atualiza a senha de) o usuário `etl` com a senha de `ETL_PASSWORD` no `.env`. Rodar o comando de novo apaga e recria o esquema vazio.

O usuário `etl` tem só o necessário para os pipelines do Apache Hop. No banco `universidade` ele pode conectar e ler as tabelas do esquema `universidade`. No banco `dw_universidade` ele pode conectar, ler, gravar e esvaziar as tabelas do esquema `estrela` e usar as sequências dos SKs. Ele não cria nem apaga tabelas. Se `go run . carregar` for executado depois, o esquema `universidade` é recriado e o `GRANT SELECT` se perde, então basta rodar `go run . estrela` de novo.

## Tabelas

`dim_departamento(sk_departamento, sigla, nome)`: a sigla é a chave natural (DCOMP, DMA etc.).

`dim_professor(sk_professor, origem, id_origem, nome, tipo_jornada, formacao, departamento_lotacao)`: `origem` é `local` (banco da universidade, `id_origem` é a `mat_professor`, que é o que a tabela `leciona` referencia) ou `ufs` (`id_origem` é o nome, porque o siape vem mascarado no CSV e não há nomes repetidos).

`dim_disciplina(sk_disciplina, codigo, nome, departamento_responsavel, cr_total)`: o código é a chave natural e é o mesmo nas duas fontes (por exemplo COMP0311).

`dim_semestre(sk_semestre, ano, periodo)`.

`fato_turma`: uma linha por turma e por professor que leciona nela. Turma sem professor gera uma linha com `sk_professor` nulo. As medidas são `num_matriculados`, `media_notas`, `num_aprovados` e `num_reprovados`. Como a granularidade é turma e professor, `num_matriculados` se repete para cada professor da mesma turma, então somar essa coluna por professor conta os alunos mais de uma vez. Para totais por turma use `count(DISTINCT codigo_turma)` ou agrupe por `codigo_turma` antes.

## Fontes e regras

Departamento: vem do CSV de unidades acadêmicas (sigla e nome) e do banco local. Quando a sigla existe nas duas fontes, vale o nome do CSV. Siglas que só existem no banco local entram com o nome local (hoje só DCOM2). A sigla CAA aparece como departamento de alguns componentes, mas não existe no CSV de unidades. Nenhuma turma de 2020 a 2026 usa esses componentes, então nenhuma linha do fato fica sem departamento.

Disciplina: vem do CSV de componentes curriculares filtrado por `nivel = 'G'` (graduação) e do banco local. Para códigos repetidos vale o CSV, e as disciplinas que só existem no banco local são acrescentadas. Hoje as 19 disciplinas locais já existem no CSV.

Professor: os professores locais vêm do PostgreSQL (`professor` junto com `usuario` e `departamento`). Professor sem usuário recebe o nome "Professor <matrícula>". Os professores da UFS vêm do CSV de docentes. A jornada é normalizada assim: `20 HORAS SEMANAIS` vira `20h`, `40 HORAS SEMANAIS` vira `40h` e `DEDICAÇÃO EXCLUSIVA` vira `DE`. A formação fica em maiúsculas nas duas fontes (DOUTORADO, MESTRADO etc.). A lotação do CSV é o nome do departamento, por isso a dimensão guarda o nome e não a sigla. Os arquivos de turmas citam 1755 docentes que não estão no CSV de docentes (aposentados, substitutos etc.). Eles entram na dimensão com origem `ufs` e só o nome preenchido, para que as turmas deles não percam o professor.

Semestre: o conjunto distinto de pares (ano, período) das turmas das duas fontes.

Fato, origem UFS: arquivos de turmas de 2020 a 2026, sem as situações `CANCELADA` e `EXCLUIDA`, e só turmas cujo componente está na dimensão de disciplinas (graduação). O `codigo_turma` do CSV ("TURMA 01") se repete entre componentes e semestres, então a chave da turma junta ano, período, componente, turma, campus, data de início e horário. Só ano, período, componente e turma deixava 170 colisões, com o campus ainda sobravam 3, e uma delas (QUI0068 TURMA 05 em 2021.1) só se separa pelo horário. A coluna `docentes` é uma lista de nomes separados por vírgula e cada nome gera uma linha do fato. Nomes repetidos na mesma turma (acontece em 33 turmas) são descartados. Os CSVs não têm notas, então `media_notas`, `num_aprovados` e `num_reprovados` ficam nulos nessas linhas. O departamento da linha é o departamento responsável pela disciplina.

Fato, origem local: turmas do PostgreSQL (`turma` com `leciona`), com `codigo_turma` igual ao `id_turma`. As medidas são calculadas por uma agregação na coleção `turma` do MongoDB, a partir do array `matriculas`: matriculados é o tamanho do array, a média é a média das notas numéricas, aprovado é nota maior ou igual a 5 e reprovado é nota menor que 5. Se a turma não tem nenhuma nota, média, aprovados e reprovados ficam nulos. Turmas criadas pelo CRUD do PostgreSQL depois do `go run . migrar` não existem no MongoDB, então entram no fato com as quatro medidas nulas.

A restrição `uq_fato (origem, codigo_turma, sk_professor)` impede carregar a mesma turma e professor duas vezes, inclusive quando o professor é nulo.

## Projeto do Apache Hop

O projeto fica em `hop/`:

```
hop/
  project-config.json        variável CSV_DIR = ${PROJECT_HOME}/dados
  dados/                     os 10 CSVs do dados.ufs.br
  metadata/rdbms/            conexões universidade e dw_universidade (usuário etl, sslmode=require)
  metadata/mongodb-connection/mongo.json
  env/exemplo-config.json    modelo das variáveis de ambiente
  env/dev-config.json        variáveis reais (fora do git)
  pipelines/                 dim_departamento, dim_disciplina, dim_professor, dim_semestre, fato_turma_ufs, fato_turma_local
  carga_estrela.hwf          workflow que esvazia o esquema e roda os pipelines nessa ordem
```

As variáveis do ambiente são PG_HOST, PG_PORT, ETL_PASSWORD, MONGO_HOST, MONGO_USER e MONGO_PASSWORD. O MONGO_HOST muda a cada sessão do Learner Lab, então ele precisa ser atualizado no `dev-config.json` antes de rodar.

O Hop 2.20 não traz o MongoDB na instalação padrão. Na pasta do Hop, rode uma vez:

```
hop marketplace install hop-tech-mongodb
```

Para registrar o projeto e o ambiente numa instalação nova do Hop (troque o caminho):

```
hop conf -pc -p engdados -ph C:\caminho\engenharia-dados\hop -pkf
hop conf -ec -e dev -eu Development -ep engdados -eg C:\caminho\engenharia-dados\hop\env\dev-config.json
```

Para rodar a carga inteira pela linha de comando:

```
hop run -j engdados -e dev -r local -f C:\caminho\engenharia-dados\hop\carga_estrela.hwf
```

Na interface gráfica, abra o projeto `engdados` com o ambiente `dev`, abra `carga_estrela.hwf` e execute. Os pipelines também podem ser executados um a um, desde que as dimensões rodem antes dos fatos.

No dia da apresentação, o IP do computador do laboratório precisa estar liberado nos grupos de segurança do RDS (porta 5432) e da EC2 (porta 27017).

A última carga completa levou cerca de 55 segundos e gerou 233 departamentos, 13002 disciplinas, 3580 professores (15 locais), 37 semestres e 92391 linhas de fato (92364 da UFS e 27 locais).
