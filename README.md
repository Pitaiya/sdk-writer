# sdk-writer

Biblioteca que entrega métodos para criar e atualizar, de forma padronizada, os arquivos que a Pitaiya mantém no repositório do cliente: o `service.yaml` e os documentos Markdown com frontmatter YAML. Ela só calcula as mudanças. Quem a usa (o `ms-context-manager`) as aplica, por Pull Request, pelo `ms-integrations`.

Veja o [desenho](docs/design.md), o [formato dos documentos](docs/frontmatter.md) e o [handoff](handoff/README.md) para escopo, decisões e pendências.

## Estado

Em Go. Já funcionam a leitura, a edição e a criação do `service.yaml` e dos documentos de contexto, preservando comentários, linhas em branco e o texto dos documentos, e o `ChangeSet`. Faltam o binário para o `desktop-app`, as migrações e remover ou mover documentos. Veja o estado no [desenho](docs/design.md).

## Uso

```go
ws, diags, err := sdkwriter.Open(fsys) // fsys é um fs.FS com a árvore do repo
ws.Manifest().SetCriticality(manifest.High)
ws.UpsertNote(note.Spec{ID: "payments-overview", Type: note.ServiceDoc, Title: "Payments", Service: "payments"})
changes, err := ws.Plan() // o serviço aplica
```

Um valor que o usuário declarou só muda com `manifest.Override()`; sem ele, o método devolve `ErrHumanOwned`. Para aplicar numa pasta local (testes), `changeset.ApplyDir(dir, changes)`.

## Verificação

```sh
gofmt -l .
go vet ./...
go test -cover ./...
go test ./... -update   # regenera os arquivos golden; revise o diff
```

O CI também roda `go test -race` e exige 90% de cobertura (sem contar o `internal/golden`, que é apoio dos testes). As amostras e as saídas esperadas ficam em `testdata/`.
