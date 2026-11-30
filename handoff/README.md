# Handoff do sdk-writer

## Escopo

Biblioteca de **escrita padronizada** dos arquivos que a Pitaiya mantém no repo do cliente (`service.yaml` e documentos Markdown com frontmatter). Ela entrega métodos que o serviço consumidor usa para montar um `ChangeSet` (arquivos a criar, alterar ou apagar). Quem aplica é o serviço.

## Decisões

- **Escritor único:** o `ms-context-manager` é o único componente que escreve esses arquivos, e usa esta biblioteca. Scanners nunca escrevem no repo do cliente.
- **Sem efeito colateral:** a biblioteca não grava no disco, não faz commit e não fala com o GitHub. A entrega por PR é do `ms-integrations`.
- **Preserva o que não é dela:** edição de YAML por nós (comentários e ordem preservados) e corpo do Markdown intocado, fora dos campos e dos blocos gerenciados.
- **Cada campo tem dono** (`human` ou `pitaiya`). Campo humano só muda com `Override`.
- **Idempotente e determinística:** planejar o mesmo estado dá `ChangeSet` vazio, e a mesma entrada gera os mesmos bytes.
- **Versionada:** `schema_version` em cada arquivo, com `Migrate`.
- O desenho completo está em [docs/design.md](../docs/design.md).

## Pendências

- Confirmar a linguagem (Go proposto) e então criar o módulo (`build: go mod init`).
- Definir os schemas: o `contracts` é a fonte da verdade, mas está vazio. Começam em `schema/`.
- Definir o esquema do frontmatter dos documentos e onde eles ficam no repo do cliente.
- Decidir se dados de scan entram no `service.yaml` e quais.
- Decidir se a biblioteca ganha suporte ao `.parrot`.
- O `pull_request.open` do `ms-integrations` precisa aceitar `delete`.

## Onde começar

[docs/design.md](../docs/design.md): modelo, garantias, métodos da v1 e estrutura de pastas.
