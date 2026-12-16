# Per-worktree dev environment

`process-compose/env.sh up` starts a full Tharsis environment for the current worktree: the API and UI run natively and
Postgres runs in a stock `postgres:18-alpine` container. Each worktree gets its own ports, hostname, database, and object
store, so several can run at once. Run everything from the directory that contains `process-compose/`.

## Prerequisites

- Docker Desktop (running), Go and Node matching `go.mod` and `frontend/package.json`
- `brew install f1bonacc1/tap/process-compose watchman`
- The Tharsis CLI (`tharsis`) and `jq` for the sample data; without them the seed is skipped
- Optional: AWS credentials with Bedrock access, only for the [AI Copilot](#ai-copilot)

## Commands

| Command | What it does |
| --- | --- |
| `process-compose/env.sh up` | Start the environment and wait for the API and UI |
| `process-compose/env.sh down` | Stop it; the database and object store are kept |
| `process-compose/env.sh restart [process]` | Restart a process; `api` (the default) is rebuilt first |
| `process-compose/env.sh logs [process]` | Follow logs: `api` (the default), `ui`, `relay`, `db`, `db-prepare`, `seed` |
| `process-compose/env.sh status` / `info` / `attach` | Process states / URLs and sign-in / dashboard |
| `process-compose/env.sh psql` | Open psql on this worktree's database |
| `process-compose/env.sh seed` | Seed sample data, if the database is empty |
| `process-compose/env.sh reset` | Delete the database and object store |
| `process-compose/env.sh purge` | Stop and delete everything created for this worktree |
| `process-compose/env.sh list` | Show the environments of every worktree |

Sign in with `martian@tharsis.local` / `martian`. UI changes hot reload; Go changes need `restart`.

## How it works

- **Ports and hostname.** Each worktree gets a block of 5 ports in 20000-29999, saved in `process-compose/.state/ports.env`,
  and serves at `http://<worktree>.localhost:<port>`, so browser sessions stay separate.
- **Database.** Container `tharsis-dev-<worktree>-<hash>-db`. Migrations run when the API starts. `db-prepare` resets the
  database and object store first if the migrations can't apply (failed migration, branch switch, or an edited applied
  migration). Set `DEV_DB_AUTO_RESET=false` to stop with an error instead.
- **State.** The API binary, object store, CLI settings, and logs live in `process-compose/.state/` (gitignored).

## Sample data

On first start the `seed` process creates the `cts` group tree with 9 workspaces, variables, the `hello/random` module,
and 6 runs: applies on `vpc` (two), `eks-cluster`, `web-app`, and `postgres`, and a speculative plan on `dns`. Runs use
`terraform_data`, so no provider downloads or cloud credentials are needed. It runs again after `reset`. Set
`DEV_SEED=false` to turn it off.

## Overrides

Put settings in `.env.dev.local` next to `process-compose/` (gitignored); it is sourced after the defaults, so any
`THARSIS_*`, `VITE_*`, `DEV_*`, or `AWS_*` value can be changed. Restart with `down` then `up` afterwards.

## AI Copilot

The Copilot is off by default. To turn it on with Bedrock, add this to `.env.dev.local`, using a profile with Bedrock access:

```sh
THARSIS_AI_ENABLED=true
THARSIS_LLM_CLIENT_PLUGIN_TYPE=bedrock
THARSIS_LLM_CLIENT_PLUGIN_DATA_REGION=us-east-2
THARSIS_LLM_CLIENT_PLUGIN_DATA_MODEL=us.amazon.nova-pro-v1:0
THARSIS_MCP_READ_ONLY=true
AWS_PROFILE=your-profile
```

If the Copilot answers "An internal error has occurred", the credentials are missing or expired; see `env.sh logs api`.

Terraform runs use the `local` job dispatcher, so jobs run inside the API process. The API listens on all interfaces;
Postgres only on 127.0.0.1.
