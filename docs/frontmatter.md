# Documentos de contexto: formato v1

Definido em uma sessão de perguntas com a pessoa em 2026-12-01. É o formato que o `sdk-writer` cria e valida, e que o desktop do `twig` e o `ms-context-manager` leem. A fonte da verdade passará a ser o `contracts`, quando ele receber os schemas.

## Onde ficam

A pasta é escolha do usuário, declarada no `service.yaml`:

```yaml
context:
  docs_dir: docs
```

- O campo é do usuário e vive no repo. Todos leem do mesmo arquivo, então não há o que sincronizar.
- Se o campo faltar, o SDK usa `docs/` e devolve um **aviso** (`context.docs_dir` não definido), para quem chama mostrar ao usuário. O SDK não escreve o campo sozinho.
- A busca é recursiva. Um `.md` só conta como documento da Pitaiya se o frontmatter tiver `id` e `type`. A documentação humana comum na mesma pasta não é tocada.
- Mudar a pasta é uma mudança explícita do usuário e gera um `ChangeSet` que move os documentos.

## Campos comuns

| Campo | Tipo | Obrigatório | Regra |
| --- | --- | --- | --- |
| `schema_version` | inteiro | sim | `1`. |
| `id` | string | sim | kebab-case (`[a-z][a-z0-9-]*`), único no repo. |
| `type` | string | sim | `service`, `runbook` ou `interface`. |
| `title` | string | sim | Título legível. |
| `service` | string | sim | Id do serviço a que o documento pertence. É a relação `documents` principal. Na v1 um repo tem um serviço, então precisa ser igual ao `id` do `service.yaml`. |
| `tags` | lista de strings | não | Rótulos livres. |
| `owners` | lista de strings | não | Strings livres: nomes, e-mails ou handles do GitHub. Não há cadastro de times. |
| `status` | string | não | `draft`, `active` ou `deprecated`. Padrão `active`. (Valores propostos, a confirmar.) |
| `links` | mapa | não | Relações, abaixo. |

## Tipos

### `service` (visão do serviço)

O que o serviço faz, responsabilidades e interfaces. Sem campos próprios na v1.

### `runbook` (runbook de alerta)

| Campo | Tipo | Obrigatório | Regra |
| --- | --- | --- | --- |
| `alerts` | lista de strings | sim, não vazia | Nomes exatos dos alertas que o runbook atende. O diagnóstico o encontra por esse nome. |

### `interface` (interface ou contrato)

| Campo | Tipo | Obrigatório | Regra |
| --- | --- | --- | --- |
| `interface` | string | sim | Nome de uma entrada de `interfaces` do `service.yaml`. O protocolo fica só lá, sem duplicar. Nome inexistente é erro. |
| `direction` | string | sim | `exposes` ou `consumes`. |
| `spec` | string | não | Caminho, no repo, do arquivo da especificação (OpenAPI, proto, esquema de evento). O SDK avisa se o arquivo não existir. A spec continua sendo a fonte da verdade e não é copiada para o documento. |

## Relações

```yaml
links:
  affects: [payments]
  depends_on: [db]
```

- Um mapa em que a chave é o tipo da relação e o valor é uma lista de alvos. Cada relação vira uma aresta no grafo do desktop do `twig`.
- Tipos aceitos: `documents` (descreve também outro serviço ou documento, além do `service`), `depends_on` (depende de) e `affects` (impacta quando falha ou muda).
- Um alvo sem prefixo é um documento do próprio repo ou um serviço. Um documento de **outro** repo se escreve `servico:documento`, por exemplo `payments:refund-runbook`.
- O SDK, que trabalha sem rede, confere os alvos do próprio repo. Os de outros repos ele valida só na sintaxe. Quem resolve é o `ms-context-manager`.

## Corpo

No MVP o texto é **só humano**. O SDK mexe apenas no frontmatter e nunca altera o corpo. Documentos produzidos pela Pitaiya, com blocos marcados `<!-- pitaiya:begin <id> -->`, vêm depois.

## Regras de escrita e validação

- **Campo desconhecido:** é preservado e gera aviso. Um erro de digitação, como `tag` no lugar de `tags`, aparece sem apagar o que o usuário escreveu.
- **Dono dos campos:** na v1 todos os campos são do usuário. A automação pode **criar** um documento e preencher o que falta, mas não troca um valor existente. Uma edição do próprio usuário (o desktop do `twig`, a web) passa `Override`. Uma exceção: os `links` só crescem, então acrescentar um alvo não exige `Override`; tirar ou trocar exige.
- **Imutáveis:** `id`, `type`, `service` e, num documento de interface, `interface` e `direction` não mudam em um documento existente.
- **Validação ao escrever:** o SDK recusa só o que a própria mudança invalida. Problemas que já existiam viram avisos e não bloqueiam as demais mudanças.
- **Ordem das chaves:** na criação, `schema_version`, `id`, `type`, `title`, `service`, os campos do tipo, `status`, `tags`, `owners`, `links`. Em edição, a ordem existente é mantida.

## Exemplos

```markdown
---
schema_version: 1
id: payments-overview
type: service
title: Visão do serviço de pagamentos
service: payments
owners: ["@time-pagamentos"]
links:
  depends_on: [db]
---
```

```markdown
---
schema_version: 1
id: high-error-rate-runbook
type: runbook
title: Taxa de erro alta
service: payments
alerts: [high-error-rate]
links:
  affects: [checkout]
---
```

```markdown
---
schema_version: 1
id: payments-http-api
type: interface
title: API HTTP de pagamentos
service: payments
interface: http-api
direction: exposes
spec: api/openapi.yaml
---
```

## Em aberto

- Confirmar os valores de `status` e o padrão `active`.
- Repos com mais de um serviço (hoje `service` precisa ser igual ao `id` do `service.yaml`).
- Nomes estáveis para os alertas: o runbook os casa por nome, então quem emite os alertas (o `observer` e o broker) precisa garanti-los.
- Um id de documento igual a um id de serviço deixa a referência sem prefixo ambígua. Precisa de uma regra.
