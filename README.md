# sdk-writer

Biblioteca que entrega métodos para criar e atualizar, de forma padronizada, os arquivos que a Pitaiya mantém no repositório do cliente: o `service.yaml` e os documentos Markdown com frontmatter YAML. Ela só calcula as mudanças. Quem a usa (o `ms-context-manager`) as aplica, por Pull Request, pelo `ms-integrations`.

Veja o [desenho](docs/design.md), o [formato dos documentos](docs/frontmatter.md) e o [handoff](handoff/README.md) para escopo, decisões e pendências.

## Estado

Só o desenho. A linguagem é Go. Ainda não há código.

## Uso previsto

```go
ws, diags, err := sdkwriter.Open(fsys)
ws.Manifest().SetCriticality(manifest.High)
changes, err := ws.Plan() // o serviço aplica
```

## Verificação

A definir com a stack. A intenção é `gofmt`, `go vet` e `go test -race -cover`.
