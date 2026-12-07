DROP SCHEMA IF EXISTS estrela CASCADE;

CREATE SCHEMA estrela;

CREATE TABLE estrela.dim_departamento (
	sk_departamento SERIAL PRIMARY KEY,
	sigla VARCHAR(20) NOT NULL UNIQUE,
	nome VARCHAR(200) NOT NULL
);

CREATE TABLE estrela.dim_professor (
	sk_professor SERIAL PRIMARY KEY,
	origem VARCHAR(5) NOT NULL CHECK (origem IN ('local', 'ufs')),
	id_origem VARCHAR(200) NOT NULL,
	nome VARCHAR(200) NOT NULL,
	tipo_jornada VARCHAR(3) CHECK (tipo_jornada IN ('20h', '40h', 'DE')),
	formacao VARCHAR(20),
	departamento_lotacao VARCHAR(200),
	CONSTRAINT uq_professor UNIQUE (origem, id_origem)
);

CREATE TABLE estrela.dim_disciplina (
	sk_disciplina SERIAL PRIMARY KEY,
	codigo VARCHAR(20) NOT NULL UNIQUE,
	nome VARCHAR(300) NOT NULL,
	departamento_responsavel VARCHAR(20),
	cr_total SMALLINT
);

CREATE TABLE estrela.dim_semestre (
	sk_semestre SERIAL PRIMARY KEY,
	ano SMALLINT NOT NULL,
	periodo SMALLINT NOT NULL,
	CONSTRAINT uq_semestre UNIQUE (ano, periodo)
);

CREATE TABLE estrela.fato_turma (
	sk_fato BIGSERIAL PRIMARY KEY,
	origem VARCHAR(5) NOT NULL CHECK (origem IN ('local', 'ufs')),
	codigo_turma TEXT NOT NULL,
	sk_professor INT REFERENCES estrela.dim_professor,
	sk_disciplina INT NOT NULL REFERENCES estrela.dim_disciplina,
	sk_departamento INT REFERENCES estrela.dim_departamento,
	sk_semestre INT NOT NULL REFERENCES estrela.dim_semestre,
	num_matriculados INT CHECK (num_matriculados >= 0),
	media_notas NUMERIC(4, 2),
	num_aprovados INT CHECK (num_aprovados >= 0),
	num_reprovados INT CHECK (num_reprovados >= 0),
	CONSTRAINT uq_fato UNIQUE NULLS NOT DISTINCT (origem, codigo_turma, sk_professor)
);
