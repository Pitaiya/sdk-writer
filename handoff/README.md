# Handoff do sdk-writer

## Escopo

Biblioteca de **escrita padronizada** dos arquivos que a Pitaiya mantém no repo do cliente (`service.yaml` e documentos Markdown com frontmatter). Ela entrega métodos que o serviço consumidor usa para montar um `ChangeSet` (arquivos a criar, alterar ou apagar). Quem aplica é o serviço.

## Decisões

- **Escritor único:** o `ms-context-manager` é o único componente que escreve esses arquivos, e usa esta biblioteca. Scanners nunca escrevem no repo do cliente.
- **Sem efeito colateral:** a biblioteca não grava no disco, não faz commit e não fala com o GitHub. A entrega por PR é do `ms-integrations`.
- **Preserva o que não é dela:** edição de YAML por trechos de texto (comentários e ordem preservados fora do bloco editado) e corpo do Markdown intocado, fora dos campos e dos blocos gerenciados.
- **Cada campo tem dono** (`human` ou `pitaiya`). Campo humano só muda com `Override`.
- **Idempotente e determinística:** planejar o mesmo estado dá `ChangeSet` vazio, e a mesma entrada gera os mesmos bytes.
- **Versionada:** `schema_version` em cada arquivo, com `Migrate`.
- **Linguagem: Go** (confirmado em 2026-12-01).
- **O escopo é metadado.** O desktop do `twig` (antes `desktop-app`) edita o conteúdo dos documentos sem passar por aqui. Se vier a editar metadados, usará o binário `sdk-writer` (JSON de entrada e saída); aplicações Go usarão o pacote `local`.
- **Fora do SDK:** o `.parrot` (gerado pelo `parrot`) e os resultados de scan (bucket do `ms-debt-manager`, com expiração).
- **Formato dos documentos (decidido em 2026-12-01):** [docs/frontmatter.md](../docs/frontmatter.md). A pasta é `context.docs_dir` no `service.yaml` (padrão `docs/`, com aviso se faltar), os tipos são `service`, `runbook` e `interface`, o corpo é só humano no MVP, e as relações são um mapa por tipo (`documents`, `depends_on`, `affects`).
- O desenho completo está em [docs/design.md](../docs/design.md).

## Pendências

- Próximos passos: `RemoveNote`, mover os documentos quando `docs_dir` muda, `Migrate`, pacote `local` e o binário `cmd/sdk-writer` com o protocolo JSON.
- Schemas: `service.yaml` e o frontmatter dos documentos já estão no `contracts` (`schemas/service-manifest` e `schemas/context-document`), com exemplos. Falta o SDK validar o que gera contra eles, fixando uma tag, e conferir se as regras em Go e os schemas dizem o mesmo.
- Resolver os pontos em aberto de [docs/frontmatter.md](../docs/frontmatter.md): valores de `status`, repos com mais de um serviço, nomes estáveis de alerta e ids ambíguos.
- Protocolo JSON do binário: só quando o desktop passar a editar metadados.
- O `pull_request.open` do `ms-integrations` precisa aceitar `delete`.

## Estado

Go 1.27 e o módulo criados. Feitos e testados (cobertura acima de 90% em todos os pacotes): `Open`, o `service.yaml` (leitores, setters com a regra de dono, `Validate`, criação), os documentos de contexto (`note`, `UpsertNote`, checagens cruzadas), o `ChangeSet` e `ApplyDir`, e o editor de YAML por trechos de texto. A lista do que falta está em [docs/design.md](../docs/design.md), seção "Estado da implementação".

## Onde começar

[docs/design.md](../docs/design.md): modelo, garantias, métodos da v1, estado da implementação e estrutura de pastas. O código começa em `workspace.go`, e o editor de YAML está em `internal/yamlx`.
