# Measure Contribution Guidelines

## General workflow

- Every feature or bug must have a task in the [project board](https://github.com/orgs/measure-sh/projects/5)
- Each task gets converted to an issue
- Pull requests must be opened against an existing issue (which in turn contains a linked task in the board)
- All pull requests must be reviewed and approved by at least 1 maintainer before merging

## Local environment setup

> [!TIP]
>
> If you just looking to try out measure, follow our [self hosting guide](https://measure.sh/docs/hosting).
>
> **The self hosting guide is the official and recommended way to try out measure.**

### Prerequisites

- Docker >= v26.1.3
- Docker Compose >= 2.27.3
- Node LTS

After cloning the repository, run the following commands for the best contribution experience. All core maintainers **MUST** follow these steps.

> [!NOTE]
>
> You would need [node](https://nodejs.org/) to run the above commands. We recommend you always stick to the `lts` version of node.
> If you need to setup node, we recommend you use [fnm (Fast Node Manager)](https://github.com/Schniz/fnm) to manage node versions. Follow [fnm's installation instructions](https://github.com/Schniz/fnm?tab=readme-ov-file#installation).

In the repo root, run

```sh
npm install
npm run prepare
```

The above commands would install the required dependencies and setup git hooks as intended. This is a one-time setup, unless you do a fresh clone again.

### Setup initial configuration

Change to `self-host` directory.

```sh
cd self-host
```

Next, configure the environment variables.

```sh
./config.sh --development --wizard
```

This will start the configuration wizard and prepare all the environment variable files tuned for local development.

### Start services

Once configuration is complete, run the following docker compose command to start all services. For starting for the first time, provide `--profile migrate` to trigger database migrations.

```sh
docker compose --profile migrate up
```

> [!NOTE]
>
> #### About Compose Profiles
>
> The `migrate` profiles are idempotent in nature. You can use it every time, though for subsequent runs you may choose to skip them.

Alternatively, you could build and up the containers in separate steps, like this.

```sh
docker compose build
docker compose --profile migrate up
```

Additionally, run the following script to finish migration.

```sh
./migrations/v0.9.x-data-backfills.sh
```

For automatic file watching using docker compose, run:

```sh
docker compose watch
# or
docker compose up --watch
```

### Local LLM

The Slack agent and docs chat use OpenRouter by default. To run them with a model on your own machine, use [llama.cpp](https://github.com/ggml-org/llama.cpp) and a local model. This example uses Qwen4 35B A3B.

Install llama.cpp and start the model server. It downloads the model on first start.

```sh
llama-server -hf unsloth/Qwen4-35B-A3B-GGUF:UD-Q4_K_XL --no-mmproj \
  --alias qwen4-35b-a3b --host 127.0.0.1 --port 8089 \
  -c 131072 -np 1 -ub 2048 --cache-ram 4096 --reasoning off \
  --temp 0.7 --top-p 0.8 --top-k 20 --min-p 0 --presence-penalty 1.5 \
  --spec-type draft-mtp --spec-draft-n-max 2
```

Then, from the `self-host` directory, start the services with these variables. They override the corresponding values in your `.env` file:

```sh
LLM_CUSTOM_URL=http://host.docker.internal:8089/v1 \
LLM_AGENT_KEY=local-key \
LLM_DOCS_CHAT_KEY=local-key \
LLM_AGENT_MODEL_SMALL=local/qwen4-35b-a3b \
LLM_AGENT_MODEL_MEDIUM=local/qwen4-35b-a3b \
LLM_AGENT_MODEL_LARGE=local/qwen4-35b-a3b \
LLM_AGENT_CUSTOM_COMPACTION_THRESHOLD=64000 \
docker compose up --build --watch
```

llama.cpp ignores the API keys, but the services still require a value for them. To return to OpenRouter, start the services without these variables.

`LLM_AGENT_CUSTOM_COMPACTION_THRESHOLD` sets the conversation size, in tokens, at which the Slack agent summarizes older messages. The agent checks the previous turn's size before the next turn runs. Set this well below the context size configured by `-c`, so the question that crosses the limit still has room to finish.

The first agent question after the model server starts takes a few minutes while the model reads the full prompt. Later questions reuse the prompt and are much faster.

### Shutdown services

To stop all services and to remove all containers, run.

```sh
docker compose --profile migrate stop
docker compose --profile migrate down
```

## Troubleshooting

In case of any issues related to incoherent state, reset your environment by running. Keep in mind that this will remove all Measure volumes and all the data contained in those volumes.

```sh
# would stop all containers and
# remove images, orphan containers, volumes & networks
docker compose down --rmi all --remove-orphans --volumes
```

And rerun.

```sh
docker compose --profile migrate up
```

### Iggy upgrade

Iggy 0.10.0 cannot read data from older versions & uses the `iggy-store` volume. After pulling, recreate the stack. Local data needs no drain. Re-run sessionator for test data.

```sh
docker compose down
docker compose --profile migrate up
```

Optionally remove the old volume.

```sh
docker volume rm measure_iggy-data
```

## Running Tests

### Backend

Backend Go tests are separated into two categories using build tags.

**Unit tests** — pure logic, no containers or external services needed:

```sh
cd backend/api && go test ./...
```

**Integration tests** — require Docker (spins up Postgres and ClickHouse via testcontainers):

```sh
go test backend/... -tags=integration
```

Run all backend tests together without cache:

```sh
go test backend/... --tags=integration -v -count=1
```

### Frontend Dashboard

```sh
cd frontend/dashboard && npm run test
```

### Android SDK

```sh
cd android/measure-android/
./gradlew :measure:testDebugUnitTest
```

### Flutter SDK

```sh
cd flutter/
melos test:all
```

### iOS SDK

```sh
cd ios/
xcodebuild test \
    -project ios/MeasureSDK.xcodeproj \
    -scheme MeasureSDKTests \
    -sdk iphonesimulator \
    -destination 'platform=iOS Simulator,name=iPhone 16 Pro,OS=18.4' \
    ONLY_ACTIVE_ARCH=YES
```

### Agent evals

The agent evals run Measure Agent against models through [OpenRouter](https://openrouter.ai/) and grade the results. Use them to check how a model change or a prompt change affects the agent. They spend real tokens, so they only run with `eval` build tag and do not run with the other tests.

There are three evals:

- `TestEvalAnswers` asks a fixed set of questions and grades each answer and the tool calls behind it. This is the job of the medium model.
- `TestEvalFunnels` asks questions about funnels and asks the agent to create, pin, reorder, change and delete them. It grades each answer and the tool calls behind it, checks the funnels each change leaves behind, and checks that the agent asks for confirmation before it changes or deletes a funnel unless the request already confirms the change. The changes run on Slack only, since `ask_question` over MCP only reads data, and one MCP case checks that the agent declines a change there. This is also the job of the medium model.
- `TestEvalCompaction` has the agent summarize long conversations, as it does when a conversation grows too large, and checks that each summary keeps the key facts and numbers, notes the open question, invents no numbers and stays short. This is the job of the small model.

Code grades what it can decide reliably, and an LLM judge grades the rest. Code checks the judge's verdicts against the graded text, and a run whose verdict does not hold up is reported as ungraded and counted as not passed. Before grading any model, each eval has the judge grade a fixed set of answers with known outcomes, and stops if it gets any of them wrong.

Use this to run the answer evals:

```sh
cd backend/agent
LLM_AGENT_KEY=<openrouter-key> \
EVAL_MODELS=deepseek/deepseek-v4-pro@azure/us,deepseek/deepseek-v4-pro-0813@deepinfra/fp8 \
EVAL_JUDGE_MODEL=deepseek/deepseek-v4-flash@deepinfra/fp8 \
EVAL_TRIALS=3 \
go test -tags eval -run 'TestEvalAnswers$' -parallel 8 -timeout 60m -v -count=1 ./agent/
```

Run the funnel evals the same way, with `-run 'TestEvalFunnels$'`.

And this to run the compaction evals:

```sh
cd backend/agent
LLM_AGENT_KEY=<openrouter-key> \
EVAL_MODELS=deepseek/deepseek-v4-flash@deepinfra/fp8 \
EVAL_JUDGE_MODEL=deepseek/deepseek-v4-flash@deepinfra/fp8 \
EVAL_TRIALS=5 \
go test -tags eval -run 'TestEvalCompaction$' -parallel 8 -timeout 20m -v -count=1 ./agent/
```

| Variable | Description |
| --- | --- |
| `LLM_AGENT_KEY` | OpenRouter API key. Required if an evaluated model or the judge uses OpenRouter; the evals are skipped if the key is missing. |
| `EVAL_MODELS` | Comma-separated OpenRouter model ids to compare. Defaults to `LLM_AGENT_MODEL_MEDIUM` for the answer evals and `LLM_AGENT_MODEL_SMALL` for the compaction evals. Append `@provider`, using a tag from the model's OpenRouter provider list such as `deepinfra/fp8`, to have only that provider serve the model. Without it, OpenRouter picks a provider for each call, and cost and latency vary between runs. Model ids starting with `local/` run on the local model server. |
| `EVAL_JUDGE_COMMAND` | Shell command to run the judge on your machine, such as a coding agent. It receives the prompt on stdin and must print only its reply to stdout. If both this and `EVAL_JUDGE_MODEL` are set, this command is used. To use `EVAL_JUDGE_MODEL` for a single run, put `EVAL_JUDGE_COMMAND=` in front of the `go test` command. |
| `EVAL_JUDGE_MODEL` | OpenRouter model ID for the judge, with an optional `@provider` as in `EVAL_MODELS`. Required unless `EVAL_JUDGE_COMMAND` is set. |
| `EVAL_JUDGE_REASONING_EFFORT` | Optional reasoning effort for `EVAL_JUDGE_MODEL`: `low`, `medium` or `high`. If unset, the model uses its default effort. |
| `EVAL_TRIALS` | How many times each case runs. Defaults to 1. Use 3 or more when comparing models, since answers vary between runs. |
| `EVAL_SURFACES` | Answer and funnel evals only. `mcp`, `slack` or both, comma-separated. Defaults to both. MCP runs send the app ids a caller would; Slack runs are thread mentions, where the model picks the apps itself and can draw charts. Cases with follow-up questions run on Slack only. |

To run evals with a local model, start the model server as described in [Local LLM](#local-llm), then set `EVAL_MODELS` to `local/` followed by a model name. The name labels the results; the server always uses the model it was started with. The example below uses Qwen4 35B A3B with Claude Code as the judge and requires no OpenRouter key:

```sh
cd backend/agent
EVAL_MODELS=local/qwen4-35b-a3b \
EVAL_JUDGE_COMMAND='claude -p --model claude-opus-5-6 --effort low --tools "" --setting-sources "" --strict-mcp-config --no-session-persistence' \
go test -tags eval -run 'TestEvalAnswers$' -parallel 1 -timeout 60m -v -count=1 ./agent/
```

Any command-line tool can serve as the judge. Use its flags to disable personal settings, instructions and tools, as in this example, because they can affect grading.

Keep `-parallel 1` when using a local model. Parallel trials share the machine, so each runs more slowly and may time out.

Trials run in parallel up to the `-parallel` limit. A pinned provider may answer a high limit with rate limit errors, which show up as failed trials.

Each run prints a summary and writes an HTML report to `backend/agent/evals/results/`, named after the eval, the run's start time and the models compared.

## Code formatting

The dashboard uses [Prettier](https://prettier.io/) to keep TypeScript and JavaScript formatting consistent regardless of which editor you use. The configuration lives in [`frontend/dashboard/.prettierrc.json`](frontend/dashboard/.prettierrc.json).

Run it manually from the `frontend/dashboard` directory:

```sh
npm run format        # format all JS/TS files in place
npm run format:check  # check formatting without writing changes
```

Linting is handled separately by ESLint:

```sh
npm run lint
```

### Editor setup

Formatting on save keeps every commit consistently formatted and means you rarely need to run the commands above by hand.

- **Zed** — works out of the box. The repo ships [`frontend/dashboard/.zed/settings.json`](frontend/dashboard/.zed/settings.json), and Prettier is bundled with Zed, so no extension is needed. Reopen the project after pulling so the settings load.
- **VS Code** — install the [Prettier extension](https://marketplace.visualstudio.com/items?itemName=esbenp.prettier-vscode), then add to your user or workspace settings:

  ```json
  {
    "editor.formatOnSave": true,
    "editor.defaultFormatter": "esbenp.prettier-vscode"
  }
  ```

- **Other editors** — any editor with a Prettier integration will pick up `.prettierrc.json` automatically.

## Writing commit messages

All commits landing in any branch are first linted in your local environment and then in CI.

- Follow [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) for all commits.
- Stick to present tense for the commit message language
- Follow these `type` rules
  - **fix:** for commits that fixes a bug and must bump semver PATCH.
  - **feat:** for commits that adds new features and must bump semver MINOR
  - **docs:** for commits that modifies user facing documentation
  - **ci:** for commits that modifies CI configuration
  - **chore:** for commits that modifies settings, configurations and everything else
- Scoping your commits is optional, but encouraged. Allowed scopes are:
  - **ios** for commits related to iOS SDK
  - **android** for commits related to Android SDK
  - **frontend** for commits related to dashboard web app
  - **backend** for commits related to backend infrastructure
  - **[and more](https://github.com/measure-sh/measure/blob/d8b2c6048d854ac3c69535f0c4d955e4758a54c9/.commitlintrc.js#L13)**
- Try not to exceed **72** characters for commit header message
- Try not to exceed **100** characters for each line in body. Break each line with newlines to remain under 100 characters.
- Make sure commit message headers are in lowercase
- Make sure commit message body & footer are always sandwiched with a single blank line

### ❌ Bad Commits

- No `type`

  ```
  fix an issue with session replay
  ```

- Incorrect `scope`

  ```
  feat(foobar): add exception symbolication
  ```

- No newline between header & body

  ```
  feat(backend): add exception symbolication
  Add android symbolication of unhandled exceptions
  ```

- Exceeding `body-max-line-length`

  ```
  fix(backend): frames not ingesting

  this is a really really really long line that is exceeding the allowed limit of max characters per line
  ```

### ✅ Good Commits

- Correct `type`

  ```
  fix: an issue with session replay
  ```

- Correct & allowed `scope`

  ```
  feat(backend): add exception symbolication
  ```

- 1 blank line between header & body

  ```
  feat(backend): add exception symbolication

  Add android symbolication of unhandled exceptions
  ```

- Each body line is within limits

  ```
  fix(backend): frames not ingesting

  this is a really really really long line that is
  exceeding the allowed limit of max characters per line
  ```

## Managing databases

When contributing to databases, please strictly follow the following guidelines.

- Ensure every migration is backward compatible.
- Optimize queries for performance and scalability.
- Make sure all database migrations are **ALWAYS** in sequence.

### Connecting to Postgres

To connect to locally running Postgres instance, use the following command from the `self-host` directory:

```sh
# when postgres service is running
docker compose exec postgres psql -U postgres -d measure

# when postgres service is _not_ running
docker compose run --rm postgres psql -U postgres -d measure
```

### Connecting to ClickHouse

To connect to locally running ClickHouse instance, use the following command from the `self-host` directory:

```sh
# when clickhouse service is running
docker compose exec clickhouse clickhouse-client -u app_admin -d measure

# when clickhouse service is _not_ running
docker compose run --rm clickhouse clickhouse-client -u app_admin -d measure
```

### ClickHouse Team Isolation

To ensure a ClickHouse read query does not return rows from other teams which the user are not part of, certain row policies enforce team isolation via per-query custom settings (`SQL_reader_team_ids` / `SQL_agent_team_ids`). These policies are applied at the connection pool level. So, if you are using the correct connection pool (reader or agent_sql), you do not need to set these custom settings yourself.

But you do need to set the team scope in your query context. Use `chquery.WithTeamScope(ctx, teamIDs...)` (reader) or `chquery.WithAgentScope(ctx, teamIDs...)` (agent_sql) to set the team scope. Unless, the feature you are working on requires to query from multiple teams, you should set the team scope to a single team ID.

Few things to keep in mind, when authoring ClickHouse read queries:

- Always set the team scope.** Use `chquery.WithTeamScope(ctx, teamIDs...)` (reader) or `chquery.WithAgentScope(ctx, teamIDs...)` (agent_sql) & pass the context down.
- **Fail-closed.** No scope set means the setting is empty, which matches **zero rows**. A read that silently returns nothing almost always means the scope was not carried on the context. **The reader pool guards this for you.** Pools wrapped by `chquery.NewReaderConn` return an error if a query reaches them without the scope set.
- When creating a new service that reads from ClickHouse, decide & use `chquery.NewReaderConn` to wrap the connection pool.
- Use `chquery.WithSettings` to merge settings, rather than calling `clickhouse.WithSettings` directly.
- **Operator/write pool is not scoped.** Ingestion & non-tenant introspection (`system.*`) use the raw operator pool by design; the policy only applies to the `reader` & `agent_sql` roles.

Basic usage:

```go
// reader query, single team (the common case)
ctx = chquery.WithTeamScope(ctx, app.TeamId)
rows, err := rch.Query(ctx, "select ... from events where app_id = ?", appID)

// reader query, several teams
ctx = chquery.WithTeamScope(ctx, teamA, teamB)

// merge more per-query settings without dropping the scope
ctx = chquery.WithSettings(ctx, clickhouse.Settings{
    "use_query_cache":      true,
    chquery.ReaderScopeKey: clickhouse.CustomSetting{Value: teamId.String()},
})

// agent_sql (LLM-generated SQL) path
ctx = chquery.WithAgentScope(ctx, teamID)
```

Under the hood the ids are comma joined into the `SQL_reader_team_ids` / `SQL_agent_team_ids` custom settings the policy reads.

### Managing Dashboard Environment Variables

Typically, there are 2 kinds of environment variables in the dashboard nextjs application. Public & Private.

1. **Public**. Variables prefixed with `NEXT_PUBLIC_...`

    - Public variables **MUST** only contain non-sensitive data.
    - Public variables are baked into the deployable artifact at build time.
    - Public variables are exposed to browsers which is a vulnerable environment.
    - Example: OAuth client identifiers, analytics service identifiers & so on.

    To manage public variables:

    1. Define them in the `self-host/compose.prod.yml` file under `dashboard.build.args` section.
    2. Define them in the `frontend/dashboard/dockerfile` file as `ARG` & pass them as environment variables in the `ENV` directive of the `builder` stage.
    3. Make sure to keep the variables in sync in both step **1** & **2**.

    Example for `self-host/compose.prod.yml`

    ```yaml
    dashboard:
      build:
        args:
          - NEXT_PUBLIC_SITE_URL=${NEXT_PUBLIC_SITE_URL}
          - NEXT_PUBLIC_YOUR_VARIABLE=${NEXT_PUBLIC_YOUR_VARIABLE}
    ```

    Example for `frontend/dashboard/dockerfile`

    ```dockerfile
    ARG NEXT_PUBLIC_SITE_URL
    ARG NEXT_PUBLIC_YOUR_VARIABLE

    ENV NEXT_PUBLIC_SITE_URL=$NEXT_PUBLIC_SITE_URL \
        NEXT_PUBLIC_YOUR_VARIABLE=$NEXT_PUBLIC_YOUR_VARIABLE
    ```

2. **Private**. Variables without the `NEXT_PUBLIC_...` prefix

    - Private variables may contain sensitive & non-sensitive data.
    - Private variables are not baked into the deployable artifact.
    - Private variables are not exposed to browsers, they are safely & securely passed to the nextjs server at runtime.
    - Example: OAuth client secrets, LLM provider API keys & other non-sensitive data.

    To manage private variables:

    1. Define them in the `self-host/.env`.
    2. Use them in the `self-host/compose.yml` under `services.dashboard.environment`.


    Example for `self-host/compose.yml`

    ```yaml
    services:
      dashboard:
        environment:
          - YOUR_VARIABLE=${YOUR_VARIABLE}
    ```

> [!CAUTION]
>
> **NEVER commit the `self-host/.env` file.**

## Migrating codebase from <= v0.8.x

1. Turn off all services

    ```sh
    # run from self-host directory
    docker compose down
    ```

2. Migrate configurations

    ```sh
    ./config.sh --development --ensure
    ```

3. Synchronize databases

    ```sh
    ./migrations/v0.9.x-sync-databases.sh
    ```

4. Run database migrations

    ```sh
    docker compose run --rm dbmate-postgres migrate
    ```

    ```sh
    docker compose run --rm dbmate-clickhouse migrate
    ```

5. Run backfills script

   ```sh
    ./migrations/v0.9.x-data-backfills.sh
    ./migrations/v0.10.x-read-optim.sh
    ```

5. Start development

    ```sh
    docker compose watch
    ```

6. Additionally, copy `postgres_dsn` and `clickhouse_dsn` variables in sessionator config.toml from [`config.toml.example`](self-host/session-data/config.toml.example)

    ```toml
    postgres_dsn = "postgresql://..."
    clickhouse_dsn = "clickhouse://..."
    ```

## Versioning

We use git tags and [semver](https://semver.org/) for versioning.

- Platform releases (Backend + Dashboard) are tagged in the following format: `v1.0.0`
- SDK releases are tagged with platform specific prefixes: `android-v1.0.0`, `android-gradle-plugin-v1.0.0`, `ios-v1.0.0` and so on

## Release process

1. Actions tab → "Prepare release" → Run workflow. Optionally set a version; leave empty to let git-cliff pick the next one from commits. A `-` suffix like `v1.2.0-rc.1` makes a prerelease.
2. Review & merge the `chore: prepare release vX.Y.Z` PR.
3. Merging tags the merge commit, creates the GitHub release & publishes images.

Both runs use the `release` environment. If it requires reviewers, approve each run when it waits.

## Manually managed versions

Dependabot is configured in [.github/dependabot.yml](.github/dependabot.yml). Commit titles use `chore(deps)`.

- Version updates: root tooling, `frontend/dashboard`, `e2e-tests`, the Go modules (one PR per dependency across modules), GitHub Actions, backend & dashboard Dockerfiles and the [self-host compose file](self-host/compose.yml)
- Security updates only: published SDKs (`android/measure-android`, `android/measure-gradle-plugin`, `kmp/measure-kmp`, `flutter/packages/measure_flutter/android` & `react-native`). Bump their dependency versions by hand and respect the minimum supported versions (Kotlin, Compose, AGP, Flutter, `analyzer`)
- Alerts only: pub (Flutter), Swift (iOS) & the `libwebp` submodule
- Excluded: samples and examples

These versions are not updated by Dependabot. Change them by hand and keep the listed locations in sync.

- Go toolchain: `go` in every `go.mod`, `go.work`, `go-version: ["1.27.x"]` in the Go workflows under `.github/workflows` & the `golang` builder image in the backend dockerfiles
- Workflow tool versions: Node, Java, Flutter, Xcode, Ruby & Yarn in `.github/workflows`. Node is also in `.node-version` & the `node:NN-slim` & `distroless/nodejsNN` bases of `frontend/dashboard/dockerfile`, which must share one major
- Compose & test pairs: Postgres, ClickHouse, Valkey & MinIO in [self-host/compose.yml](self-host/compose.yml) and [backend/testinfra](backend/testinfra), MinIO also in `backend/ingest-worker/symbolicator/symbolicator_test.go`
- Symbolicator in [self-host/compose.yml](self-host/compose.yml) & `backend/ingest-worker/symbolicator/symbolicator_test.go` with the golden files in `backend/ingest-worker/symbolicator/testdata`
- Iggy server in [self-host/compose.yml](self-host/compose.yml) & the backend Go client (`github.com/apache/iggy/foreign/go` in the backend `go.mod` files) are bumped together. Client & server must be the same version. A server upgrade may need a fresh data volume
- ClickHouse `compatibility` setting: `rg '"compatibility"' backend` lists the sites
- Minimum Docker & Docker Compose versions in [self-host/install.sh](self-host/install.sh)
- SwiftLint `latest` in [.github/workflows/ios.yml](.github/workflows/ios.yml)
- `measureIosSdk` version & revision in [react-native/package.json](react-native/package.json)

## Documentation
- Public facing docs are MDX pages in [frontend/dashboard/content/docs](frontend/dashboard/content/docs), rendered at [measure.sh/docs](https://measure.sh/docs) with fumadocs - self host guide, SDK guides, feature docs and so on. The REST API reference is generated from the OpenAPI specs in [frontend/dashboard/content/openapi](frontend/dashboard/content/openapi); edit the specs, not the generated pages under content/docs/api
- Main folder of subproject should link to main guide. ex: [frontend README](frontend/dashboard/README.md) has link to self hosting and local dev guide
- Non public facing docs can stay in sub folder. ex: [backend benchmarking README](backend/benchmarking/README.md) which describes its purpose
- To add a doc page, create `frontend/dashboard/content/docs/<slug>.mdx` with `title` and `description` frontmatter (plus `seoTitle` when the search-facing title should be longer), then add its entry to the folder's `meta.json` for sidebar ordering. Search, llms.txt and the sitemap all derive from the content files at build time. Content links use absolute `/docs/...` routes and images go in `frontend/dashboard/public/docs/assets`

### Updating the REST API reference

The API reference at [measure.sh/docs/api](https://measure.sh/docs/api) is generated, not hand-written. To change it:

1. Edit the OpenAPI 3.1 specs in [frontend/dashboard/content/openapi](frontend/dashboard/content/openapi): `dashboard.yaml` for the dashboard API, `sdk.yaml` for the SDK ingestion API. Operations, request/response schemas, descriptions and tags all come from here, and the specs should match the Go handlers they describe.
2. There is no manual generation step. `scripts/generate_api_docs.mjs` runs as part of `npm run dev`, `npm run build` and `npm test`, wipes the previous output and regenerates one page per operation under `frontend/dashboard/content/docs/api/`, grouped into a folder per tag. The generated pages are gitignored; do not edit them.
3. Sidebar labels come from the spec: each operation page is titled by its `summary`, and tag folders are titled by the tag name. The only hand-maintained files in the reference are `content/docs/api/index.mdx` (the overview page) and the `meta.json` of each section, which control section titles and ordering.
4. To add a whole new spec (a third API surface), add the yaml to `content/openapi/`, add a section entry in `scripts/generate_api_docs.mjs`, commit a `meta.json` for it and extend the `.gitignore` patterns that keep its generated pages out of the repo.

## Blog

- Blog posts are MDX files in [frontend/dashboard/content/blog](frontend/dashboard/content/blog), rendered at [measure.sh/blog](https://measure.sh/blog) with fumadocs. One flat file per post, no subfolders
- To add a post, create `frontend/dashboard/content/blog/<kebab-case-slug>.mdx`; the file name is the URL slug. Frontmatter takes `title`, `description`, `date` (a quoted `"YYYY-MM-DD"` string), `author` with `name` and `avatar` (an image path, e.g. `/images/profile_pics/profile_name.webp`), an optional `image` (the social share card, usually the hero image under `/blog/assets/...`; link previews fall back to the generic site image without it), and an optional `tags` list
- Tags must be lowercase kebab-case; the build rejects anything else because tags appear verbatim in `/blog/tags/<tag>` URLs. Every tag any post carries gets a listing page automatically
- The frontmatter title renders as the page H1, so body sections start at `##`. Sections at `#` produce a second H1 per section and break the inline table of contents indentation
- Images are in [frontend/dashboard/public/blog/assets](frontend/dashboard/public/blog/assets) and are referenced with absolute `/blog/assets/...` paths; content links also use absolute routes (`/blog/...`, `/docs/...`)
- The index at `/blog` (newest first), the tag pages, the RSS feed at `/blog/rss.xml`, the per-post markdown at `/blog/<slug>.md`, llms.txt and the sitemap all derive from the content files at build time.
