# Kaana

Kaana runs `https://kaana.ai/v1` and owns inference execution and economic policy,
accounting and invoicing under the accepted [ADR 0010](docs/adr/0010-kaana-sells-and-invoices.md).
Oxy supplies identity, accounts, credentials and Console. Production is transitioning:
legacy Oxy grants retain their original settlement authority until a reviewed cutover.
Gemies owns the agent runtime, including the official Alia gemie.

## Commands

| Command | Does |
|---|---|
| `bun run lint` | Read-only style and lint checks. |
| `bun run format` | Writes formatting. |
| `bun run typecheck` | Type checks. |
| `bun run test` | Tests. |
| `bun run check` | What CI runs: lint, typecheck and test together, never modifying files. |

They wrap the Makefile (`bun run check` is `make check`, every CI gate in CI's order at CI's
pinned versions); Go and TypeScript run together, Biome over `packages/` and `tools/` only.
`make help` lists every target and `make tools` reports missing local tools. The pre-push hook
runs only the seconds-long subset of `check` (no Go build, lint or tests, no database):
[docs/pre-push-verify.md](docs/pre-push-verify.md).

```bash
bun install --frozen-lockfile  # first, for the TypeScript workspace
make test-integration          # needs KAANA_POSTGRES_TEST_URL; refuses to skip
bun run lint:fix               # apply Biome fixes
```

## Map

- Start at [docs/lanes.md](docs/lanes.md) (the two ways in and who decides what), then
  [docs/inference-rules.md](docs/inference-rules.md): the Oxy-wide inference rules
  (names, the one canonical origin, who may call a provider, key custody). Other repos
  link to it.
- [docs/rules.md](docs/rules.md): secrets, customer data, tests and working rules.
- Public developer docs are `docs/public/*.mdx` with `title`, `description` and `order`
  frontmatter. The Oxy website publishes everything under the `docsPath` in `docs.config.json`
  (`docs/public/`), so they describe `https://kaana.ai/v1` for callers, never internals, and
  nothing internal goes in that folder. Everything else under `docs/` is for reviewers.
- Most topic docs end with "Rules a reviewer applies" (the others are records, reference
  or single-provider notes); read it before touching that area.
  - schema, boundary: [architecture](docs/architecture.md) ([findings log](docs/architecture-findings.md)), [identity-and-routing](docs/identity-and-routing.md)
  - envelope, descriptor, catalogue: [contract](docs/contract.md) ([history](docs/contract-history.md)), [operating](docs/operating.md)
  - executor, breakers, retries: [routing](docs/routing.md)
  - publisher, withholding: [inventory](docs/inventory.md)
  - provider keys, BYOK: [key-pools](docs/key-pools.md), [customer-provider-credentials](docs/customer-provider-credentials.md)
  - provider amounts: [cost](docs/cost.md)
  - public dialects: [anthropic-messages](docs/anthropic-messages.md), [json-repair](docs/json-repair.md), [decisions](docs/decisions.md)
  - providers: [adapters](docs/adapters.md), [provider-onboarding](docs/provider-onboarding.md) ([dated reviews](docs/provider-onboarding-log.md)), [realtime](docs/realtime.md) ([findings](docs/realtime-findings.md)), [openai-audio](docs/openai-audio.md), [elevenlabs](docs/elevenlabs.md), [deepgram](docs/deepgram.md)
  - rollout records (history, not rules): [schema-0013](docs/schema-0013-cutover-2026-09-24.md), [credential-id cutover](docs/provider-credential-id-cutover.md), [credential destruction](docs/provider-credential-destruction-2026-11.md), [credential handoff 2026-11-19](docs/provider-credential-handoff-20261119.md), [first-party-producer](docs/first-party-producer.md), [first-party-transport](docs/first-party-transport.md), [platform-activity](docs/platform-activity.md), [groq-token-capacity](docs/groq-token-capacity-2026-09-13.md), [scoped-attempt-claims](docs/scoped-attempt-claims.md)
  - native authority rollout: [native-admission-cutover](docs/native-admission-cutover.md)
  - decisions: [docs/adr/](docs/adr/); reproducibility claims: [determinism](docs/determinism.md)

## Conventions that differ from defaults

- Kaana's canonical signed origin is `https://kaana.ai`; never add a Kaana hostname
  under `oxy.so`. Identifiers use `kaana`, `KAANA_*`, `X-Oxy-Kaana-*`.
- The contract source is `packages/contracts` (Zod), flowing Zod -> descriptor -> Go.
  Regenerate `internal/contract/descriptor.json` and `packages/contracts/openapi.json`
  (`make contract`); never hand-edit them, they are byte-exact outputs.
- Biome covers only `packages/**` and `tools/**` (ADR 0002). Widening it would rewrite
  `configs/**`, `.github/*.json` and the generated files.
- The model catalogue is `configs/public-catalogue.json`, Kaana's alone; add no field
  without primary evidence ([operating](docs/operating.md#the-declared-catalogue)).
- An Oxy id is opaque: never parse it, join on it or use it as a primary key.
- No `TODO`/`FIXME`/shims; wrap errors for `errors.Is`; Conventional Commits.
- First-party never asks people for permissions: this service acts for a person with `actingFor`
  on what oxy's first-party registry declares (oxy ADR 0066); permissions, scopes and consent are
  only for third parties.

## Boundaries

Never:
- put a provider key, endpoint secret or Oxy secret in the repo, a test, CI or an env
  var; keys live only as PostgreSQL KMS ciphertext ([key-pools](docs/key-pools.md)).
- persist or log a prompt (images included), a completion or a user IP: it is customer data.
- attempt a route no durable admission or legacy signed envelope/grant authorized, or add a field the contract
  lacks (`notApplicable` for unexchanged shapes): callers and Kaana would diverge.
- expose upstream provider cost in inference responses. Customer prices and charges belong
  to Kaana's canonical financial contracts; exact decimal arithmetic and durable journals
  are required, never floating-point money ([ADR 0010](docs/adr/0010-kaana-sells-and-invoices.md)).
- activate financial migration, move balances or configure a seller without reviewed
  population, legal/fiscal configuration, reconciliation and cutover evidence.
- run `npm publish` locally: merging a version bump to `main` publishes it through
  `release-packages.yml` ([npm releases](https://github.com/OxyHQ/oxy/blob/main/docs/npm-releases.md)).

Ask first: widening the contract, adding a provider, changing breaker or retry
semantics, touching the key store schema, or anything that moves money or balances.

## Testing

- Run `bun run check` (`make check`) before opening a PR; it is the definition of done, and CI runs the same.
- Credential store changes also need `make test-integration`.
- A new gate needs a positive control; mutation-test what is load-bearing
  ([docs/rules.md](docs/rules.md#tests), [gate writing](https://github.com/OxyHQ/oxy/blob/main/docs/engineering/gate-writing.md)).

## PRs and commits

Conventional Commits, one concern per PR, branch from `main`. Merged is not deployed:
say whether a rollout, migration or canary has run ([inference-rules](docs/inference-rules.md#source-state-is-not-production-state)).

## Secrets

None are needed to build or test. `KAANA_POSTGRES_TEST_URL` comes from your own local
Postgres; never print it or any `*_DATABASE_URL`.

## Links

[Oxy engineering standards](https://github.com/OxyHQ/oxy/blob/main/docs/engineering/standards.md),
[lint and format](https://github.com/OxyHQ/oxy/blob/main/docs/engineering/lint-and-format.md),
[infra and deploys](https://github.com/OxyHQ/oxy-infra) (private).

Owner: Kaana maintainers. Last reviewed: 2026-11-12.
