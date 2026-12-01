# Desenho do sdk-writer

## O que é

Uma biblioteca que entrega **métodos** para criar e atualizar, de forma padronizada, os arquivos que a Pitaiya mantém no repositório do cliente: o `service.yaml` e os documentos Markdown com frontmatter YAML. O serviço que a usa **aplica** o resultado.

A biblioteca **nunca grava no disco, não faz commit e não fala com o GitHub**. Ela recebe a árvore atual do repositório, aplica as mudanças em memória e devolve um conjunto de mudanças (`ChangeSet`) com os arquivos a criar, alterar ou apagar.

## Linguagem

**Go**, confirmado pela pessoa em 2026-12-01. O único serviço que aplica é o `ms-context-manager`, em Go, e a edição de YAML por nós (`yaml.v3`) preserva comentários, o que o desenho exige.

## Quem usa e como

| Componente | Relação |
| --- | --- |
| `ms-context-manager` (Go) | Único escritor. Importa a biblioteca, monta o `ChangeSet` e o entrega ao `ms-integrations` (`pull_request.open`). |
| `ms-integrations` | Aplica o `ChangeSet` no repo do cliente, abrindo o PR. Não conhece o formato dos arquivos. |
| `desktop-app` (TS) | Não importa a biblioteca. Para editar uma cópia **local**, chama o binário `sdk-writer` (veja "Uso em aplicação local"). Para o que a Pitaiya escreve no repo do cliente, passa pelo `ms-context-manager`. |
| `parrot` (Ruby) | Só lê o `service.yaml` e valida contra o mesmo schema. Não escreve. |
| scanners | Nunca escrevem no repo do cliente. |

## Modelo: abrir, alterar na memória, planejar

```go
ws, diags, err := sdkwriter.Open(fsys) // fs.FS somente leitura com a árvore do repo

ws.Manifest().SetCriticality(manifest.High)
ws.Manifest().SetDependencies("db", "cache")
ws.UpsertNote(note.Spec{ID: "api", Type: "domain", Title: "API", Links: []string{"db"}})

changes, err := ws.Plan() // ChangeSet em relação ao que foi aberto
```

Quem chama aplica o resultado. O `ms-context-manager` envia `changes.Files` ao `ms-integrations`. Em testes e no desenvolvimento local, `changeset.ApplyDir(dir, changes)` grava numa pasta.

Um `ChangeSet` é uma lista de `FileChange{Path, Op, Content, Diff}`, com `Op` igual a `create`, `update` ou `delete`, e `Empty()` para saber se não há nada a fazer.

## Formato dos documentos

O frontmatter dos documentos de contexto (`service`, `runbook` e `interface`), a pasta dos documentos (`context.docs_dir` no `service.yaml`) e as relações do grafo estão em [frontmatter.md](frontmatter.md).

## Garantias

1. **Sem efeito colateral.** Só lê a árvore recebida e devolve dados.
2. **Preserva o que não é dela.** No YAML, comentários, ordem das chaves e estilo ficam como estão (a edição é por nós, não por reserialização). No Markdown, o corpo é preservado byte a byte. A biblioteca só mexe no frontmatter e nos blocos gerenciados, delimitados por `<!-- pitaiya:begin <id> -->` e `<!-- pitaiya:end <id> -->`.
3. **Cada campo tem dono.** O schema marca cada campo como `human` (declarado pelo usuário, como a `criticality`) ou `pitaiya` (mantido por nós). Mudar um campo humano exige `Override`. Sem ele, o método devolve `ErrHumanOwned` e o arquivo não muda.
4. **Idempotente.** Planejar o mesmo estado duas vezes dá um `ChangeSet` vazio. Não nasce PR vazio nem ruído.
5. **Determinística.** A mesma entrada gera os mesmos bytes: ordem de chaves estável, quebra de linha LF, nenhum carimbo de data.
6. **Versionada.** Cada arquivo traz `schema_version`. A biblioteca lê versões antigas e as migra (`Migrate`), recusa escrever uma versão mais nova que a que conhece e preserva campos que não conhece.
7. **Diagnósticos, não pânico.** `Open` tolera arquivo malformado e devolve `[]Diagnostic{Path, Line, Severity, Message}`.

## Métodos da v1

| Método | O que faz |
| --- | --- |
| `Open(fsys)` | Lê o `service.yaml` e os documentos da árvore e devolve um `Workspace` e os diagnósticos. Um `service.yaml` ausente não é erro. |
| `Manifest()` | Acesso ao `service.yaml`: leitores (`ID`, `Kind`, `Summary`, `Stack`, `Interfaces`, `Dependencies`, `Criticality`, `DocsDir`) e `Set*` tipados (`SetSummary`, `SetStack`, `SetDependencies`, `SetCriticality`, `SetDocsDir`). |
| `CreateManifest(spec)` | Cria um `service.yaml` novo, com as chaves numa ordem fixa. |
| `UpsertNote(spec)` e `RemoveNote(id)` | Cria, atualiza ou remove um documento. Só toca o frontmatter e os blocos gerenciados. |
| `Link(from, to, relation)` | Registra uma relação entre documentos ou serviços no frontmatter. |
| `Validate()` | Confere os arquivos contra o schema da versão deles. |
| `Plan()` | Devolve o `ChangeSet`. |
| `Migrate(path, version)` | Sobe um arquivo para outra versão do schema. |
| `changeset.ApplyDir(dir, cs)` | Aplica numa pasta (testes e uso local). |

## Estado da implementação

Feito e testado: `Open`, `Manifest()` com leitores e setters, `CreateManifest`, `Validate`, `Plan`, o `ChangeSet` com `ApplyDir` (que usa `os.Root`, então não sai da pasta nem por link simbólico) e o editor de YAML por trechos.

- **Edição por trechos de texto, não por nós.** Só chaves do nível de cima são editadas. O bloco de uma chave vai da linha dela até a última linha de conteúdo antes da próxima chave. Comentários e linhas em branco fora do bloco ficam intactos; dentro de um bloco reescrito os comentários se perdem, exceto o do fim de um valor de uma linha. Isso preserva mais do que reserializar com `yaml.v3`, que descartaria linhas em branco.
- **Validação em código Go**, por campo. Os JSON Schemas embutidos (`schema/`) ficam para quando o `contracts` os tiver.
- **`FileChange` sem `Diff` por enquanto.**
- **Quem muda um valor do usuário** passa `manifest.Override()`; sem ele, `ErrHumanOwned`.

Falta: o pacote `note` (documentos, `UpsertNote`, `Link`), `Migrate`, o pacote `local`, o binário `cmd/sdk-writer` e as árvores golden.

## Uso em aplicação local (desktop-app)

O `desktop-app` é Electron e TypeScript e trabalha em repositórios locais, então não pode importar um pacote Go. A mesma implementação serve por dois caminhos, sem duplicar a lógica:

- Pacote `local`, para aplicações Go: `local.Open(dir)` abre uma pasta (sobre `os.DirFS`) e `local.Apply(dir, changes)` grava o `ChangeSet` nela.
- **Binário `sdk-writer`** (`cmd/sdk-writer`), compilado para cada sistema e empacotado no app. O `desktop-app` o chama como processo, com JSON de entrada (as operações) e de saída (o `ChangeSet` ou os diagnósticos). Subcomandos: `plan`, `apply` e `validate`. Esse é o caminho recomendado.

A alternativa seria compilar para WebAssembly e rodar dentro do Electron. Funciona, mas o binário é mais simples de depurar e de atualizar. Uma versão em TypeScript duplicaria as garantias e foi descartada.

Na cópia local quem decide commitar é a pessoa que usa o app. Isso não contradiz o escritor único: o `ms-context-manager` continua sendo o único escritor **automatizado** no repo do cliente, por PR.

## O `.parrot` fica de fora

O `.parrot` é gerado pelo próprio `parrot` (hoje não existe um comando para isso, e um `parrot init` é a ideia). A biblioteca não o conhece.

## Dados de scan fora do `service.yaml`

O resultado de cada execução não vai para o `service.yaml`: seria um PR a cada scan. O relatório bruto fica num bucket, guardado pelo `ms-debt-manager`, com expiração. No `service.yaml` ficam só fatos estáveis (dependências, interfaces).

## O que não é responsabilidade dela

- Git, GitHub e PR: do `ms-integrations`.
- Decidir **o que** escrever e quando: do `ms-context-manager`.
- Ler o repo do cliente: quem chama monta o `fs.FS` (o `ms-context-manager` lê pelo `ms-integrations`).

## Estrutura do repositório

```
sdk-writer/
  go.mod                 módulo github.com/Pitaiya/sdk-writer
  workspace.go           pacote raiz sdkwriter: Open, Workspace, Plan
  manifest/              service.yaml: leitores, Set*, Validate, New            (feito)
  changeset/             ChangeSet, FileChange, ApplyDir                       (feito)
  diagnostic/            Diagnostic e Severity                                  (feito)
  internal/yamlx/        edição de YAML por trechos de texto                    (feito)
  note/                  documento Markdown com frontmatter, blocos gerenciados (falta)
  schema/                JSON Schemas embutidos (go:embed) e Migrate            (falta)
  local/                 abrir e aplicar numa pasta local (os.DirFS)            (falta)
  cmd/sdk-writer/        binário com plan, apply e validate (JSON)              (falta)
  internal/mdx/          separar e juntar frontmatter, achar blocos gerenciados (falta)
  testdata/              árvores de entrada e saída esperada (golden)           (falta)
  docs/design.md         este documento
  handoff/README.md      escopo, decisões e pendências
```

## Testes

- **Golden:** árvore de entrada, mudança aplicada e `ChangeSet` esperado, em `testdata/`.
- **Idempotência:** planejar duas vezes dá vazio.
- **Preservação:** com comentários e texto humano gerados ao acaso, o que está fora dos campos e blocos gerenciados continua idêntico.
- **Determinismo:** a mesma entrada gera os mesmos bytes, qualquer que seja a ordem das chamadas.
- **Round-trip:** abrir e planejar sem alterar nada não muda nenhum arquivo.
- **Schema:** todo arquivo gerado valida contra o schema da versão dele.
- As árvores de `testdata/` podem ser reaproveitadas pelo `parrot` e por qualquer leitor para validar a leitura.
- CI (`.github/workflows/ci.yml`): `gofmt`, `go vet`, `go build` e `go test -race` com piso de cobertura de 90%. O `-race` roda só no CI: o gcc do MinGW desta máquina é antigo demais para ele.
- Propriedades já feitas no editor de YAML: com 300 documentos aleatórios (comentários e linhas em branco), editar uma chave nunca altera o que está antes nem depois do bloco dela.

## Versionamento

Tags semânticas `vX.Y.Z`. Os serviços fixam a versão no `go.mod`. O repo é público, então `go get github.com/Pitaiya/sdk-writer@vX.Y.Z` não precisa de credencial.

## Em aberto

- **Fonte do schema.** O `contracts` é a fonte da verdade. Como ele está vazio, os schemas começam em `schema/` e se mudam para lá depois, com um teste que acuse divergência. A reconciliação com o `contracts` fica para depois.
- **Formato dos documentos:** definido em [frontmatter.md](frontmatter.md). Restam os pontos em aberto dele.
- **Protocolo JSON do binário** usado pelo `desktop-app`.
- **`pull_request.open`** do `ms-integrations` precisa aceitar `delete` além de `create` e `update`, para entregar um `ChangeSet` completo.
