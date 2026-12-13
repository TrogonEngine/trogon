# Trogon Ridgeline · terreno por semente

Na raiz do SDK ou da cópia portátil, com Go 1.27, execute os comandos abaixo.

```sh
go run ./examples/ridgeline -seed 42
go run ./examples/ridgeline -seed 42 -json > terrain.jsonl
go test -count=1 ./switchyard ./examples/ridgeline
```

Cada célula mede um metro no plano X/Z. A amostra tem 64 colunas e 21 linhas. A saída JSON Lines tem uma célula por linha, com coordenadas globais, altura em centímetros e material. O símbolo `~` representa água, `.` é grama, `T` é árvore, `^` é rocha e `=` é passagem.

```text
terrain ───┐
           ├── height ───┬── surface
corridor ──┘             │
    └────────────────────┘
```

O [grafo do Switchyard](../../switchyard/graph.go) avalia nós personalizados sobre campos escalares inteiros. A [aplicação](main.go) escolhe as regras de terreno. Para ver a diferença, troque a semente. Para alterar a densidade das árvores, ajuste o limiar de 16 em `surface`. A camada de altura e a passagem devem permanecer iguais.

O teste de partição compara 100 sementes em regiões desalinhadas e fora de ordem. O teste da prévia verifica o mapa textual contra cada linha do JSON e compara as sementes 42 e 43. Os arquivos são dados de demonstração. A integração ao formato de cenas e ao editor visual está [planejada](../../docs/authoring.pt-BR.md).
