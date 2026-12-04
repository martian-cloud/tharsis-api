PROTOC_VERSION=25.6
GO_VERSION = 1.26.10
MODULE = $(shell go list -m)
VERSION ?= $(shell git describe --tags --always --match=v* 2> /dev/null || echo "1.0.0")
BUILD_TIMESTAMP ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
PACKAGES := $(shell go list -tags noui ./... | grep -vE '/vendor/|/node_modules/')
LDFLAGS := -ldflags "-X main.Version=${VERSION} -X main.BuildTimestamp=${BUILD_TIMESTAMP}"

DB_NAME ?= tharsis
DB_PORT ?= 5432

DB_URI ?= pgx://postgres:postgres@localhost:$(DB_PORT)/$(DB_NAME)?sslmode=disable#gitleaks:allow
MIGRATE := docker run --user $(shell id -u):$(shell id -g) -v $(shell pwd)/internal/db/migrations:/migrations --network host migrate/migrate:v4.18.3 -path=/migrations/ -database "$(DB_URI)"

# Build targets
.PHONY: build-tharsis
build-tharsis:  ## build the tharsis binary (includes UI)
	@echo "Building UI..."
	@cd frontend && npm ci >/dev/null && npm run build
	@echo "Building tharsis binary..."
	CGO_ENABLED=0 go build ${LDFLAGS} -a -o apiserver $(MODULE)/cmd/apiserver

.PHONY: build-api
build-api:  ## build the API binary (no UI)
	CGO_ENABLED=0 go build ${LDFLAGS} -tags noui -a -o apiserver $(MODULE)/cmd/apiserver

.PHONY: build-job-executor
build-job-executor:  ## build the binaries
	CGO_ENABLED=0 go build ${LDFLAGS} -a -o job $(MODULE)/cmd/job

.PHONY: build-runner
build-runner:  ## build the binaries
	CGO_ENABLED=0 go build ${LDFLAGS} -a -o runner $(MODULE)/cmd/runner

# Code quality targets
.PHONY: lint
lint: ## run linting on Go and UI code
	@echo "Checking go.mod..."
	@go mod tidy -diff > /dev/null
	@echo "Linting Go code..."
	@revive -set_exit_status $(PACKAGES)
	@echo "Checking Go formatting..."
	@UNFORMATTED=$$(gofmt -l . 2>/dev/null | grep -v vendor | grep -v testdata | grep -v '/pkg/mod/' | grep -v node_modules); \
	if [ -n "$$UNFORMATTED" ]; then \
		echo "Files not formatted:"; \
		echo "$$UNFORMATTED"; \
		exit 1; \
	fi
	@echo "Checking migration file ordering..."
	@git rev-parse --verify -q origin/main > /dev/null || { echo "ERROR: origin/main not found; run: git fetch origin main"; exit 1; }
	@MAIN_MAX=$$(git ls-tree -r --name-only origin/main -- internal/db/migrations/ 2>/dev/null \
		| grep -oE '[0-9]{14}' | sort | tail -1); \
	if [ -n "$$MAIN_MAX" ]; then \
		STALE=$$({ git diff --name-only --diff-filter=A origin/main HEAD -- internal/db/migrations/ 2>/dev/null; \
			git ls-files --others --exclude-standard internal/db/migrations/ 2>/dev/null; } \
			| grep -oE '[0-9]{14}' | sort -u \
			| awk -v max="$$MAIN_MAX" '$$0+0 < max+0'); \
		if [ -n "$$STALE" ]; then \
			printf 'ERROR: Migration timestamp(s) predate latest in main (%s): %s\n' "$$MAIN_MAX" "$$STALE"; \
			echo "Regenerate with: migrate create -ext sql -dir internal/db/migrations <name>"; \
			exit 1; \
		fi; \
	fi
	@echo "Checking for duplicate migration versions..."
	@DUPES=$$(ls internal/db/migrations/ | grep -E '\.sql$$' \
		| sed -E 's/^([0-9]{14})_(.*)\.(up|down)\.sql$$/\1 \2/' | sort -u \
		| awk '{print $$1}' | uniq -d); \
	if [ -n "$$DUPES" ]; then \
		printf 'ERROR: Migration version(s) used by more than one migration: %s\n' "$$DUPES"; \
		echo "Regenerate with: migrate create -ext sql -dir internal/db/migrations <name>"; \
		exit 1; \
	fi
	@echo "Linting UI code..."
	@cd frontend && npm run lint

.PHONY: vet
vet: ## run golint on all Go package
	@go vet -tags noui ./...

.PHONY: fmt
fmt: ## run "go fmt" on all Go packages
	@go fmt $(PACKAGES)

.PHONY: generate
generate: ## run go generate
	go generate -v ./...

.PHONY: protos
protos: ## generate code from a .proto file with protoc cli.
	@echo "Verify correct protoc version installed"
	@if [ $(shell which protoc | wc -l) = 0 ] || [ "$(shell protoc --version | awk '{print $$2}')" != $(PROTOC_VERSION) ]; then \
  		echo "Required protoc version is not installed. $(shell protoc --version | awk '{print $$2}') detected, $(PROTOC_VERSION) required."; \
  		echo "You can install the correct version from https://github.com/protocolbuffers/protobuf/releases/tag/v$(PROTOC_VERSION) or consider using nix."; \
		echo "See installation instructions https://grpc.io/docs/protoc-installation/#install-pre-compiled-binaries-any-os"; \
  		exit 1; \
	fi

	@go install tool

	@echo "Generating code from protos"
	protoc --go_out=pkg/protos/gen --go_opt=paths=source_relative \
		--go-grpc_out=pkg/protos/gen --go-grpc_opt=paths=source_relative \
		--proto_path=pkg/protos pkg/protos/*.proto

	@echo "Protos successfully generated"

# Test targets
.PHONY: test
test: ## run unit tests
	go test -tags noui ./...

.PHONY: integration
integration: ## run DB layer integration tests
	test/integration/run-integration-tests.sh

# UI targets
.PHONY: build-ui
build-ui: ## build the UI for production
	cd frontend && npm ci >/dev/null && npm run build

.PHONY: dev-ui
dev-ui: ## start the UI development server
	cd frontend && npm ci && npm start

.PHONY: relay
relay: ## run the UI relay compiler
	cd frontend && npm run relay

.PHONY: update-schema
update-schema: ## update the GraphQL schema
	cd frontend && npm run update-schema

# Docker targets
.PHONY: build-tharsis-docker
build-tharsis-docker:
	docker build --target tharsis -t tharsis/tharsis .

.PHONY: build-job-docker
build-job-docker:
	docker build --target job-executor -t tharsis/job-executor .

.PHONY: build-runner-docker
build-runner-docker:
	docker build --target runner -t tharsis/runner .

.PHONY: run-tharsis-docker
run-tharsis-docker:
	docker run -it -p 8000:8000 -p 9090:9090 -v ~/.aws:/root/.aws --env-file .env.docker tharsis/tharsis

# Database targets
# db-upgrade runs pg_upgrade in a named volume: Docker Desktop bind mounts report root ownership, so the old server refuses to start there
.PHONY: db-upgrade
db-upgrade: ## upgrade existing Postgres data in testdata/postgres to 18 (no-op if already upgraded)
	@mkdir -p testdata/postgres
	@old=$$(docker run --rm -v $(shell pwd)/testdata/postgres:/var/lib/postgresql alpine sh -c 'cd /var/lib/postgresql; v=$$(cat PG_VERSION 2>/dev/null); if [ -n "$$v" ] && [ "$$v" != 18 ]; then find 18 -delete 2>/dev/null; mkdir -p $$v/data; find . -mindepth 1 -maxdepth 1 ! -name $$v -exec mv {} $$v/data/ \; ; fi; for f in */data/PG_VERSION; do [ -f "$$f" ] && [ ! -f 18/docker/PG_VERSION ] && echo "$${f%%/*}"; done; true'); \
	if [ -n "$$old" ]; then \
		echo "Upgrading Postgres $$old data to 18..."; \
		docker volume rm -f $(DB_NAME)-pgupgrade >/dev/null; \
		docker run --rm -e POSTGRES_INITDB_ARGS=--no-data-checksums -v $(DB_NAME)-pgupgrade:/var/lib/postgresql \
			-v $(shell pwd)/testdata/postgres:/src --entrypoint sh tianon/postgres-upgrade:$$old-to-18 -c \
			"cp -a /src/$$old /var/lib/postgresql/ && docker-upgrade pg_upgrade --link \
			&& echo 'host all all all scram-sha-256' >> /var/lib/postgresql/18/docker/pg_hba.conf \
			&& rm -rf /src/18 && cp -a /var/lib/postgresql/18 /src/18" \
			|| { docker run --rm -v $(shell pwd)/testdata/postgres:/src alpine rm -rf /src/18; docker volume rm -f $(DB_NAME)-pgupgrade >/dev/null; exit 1; }; \
		docker volume rm -f $(DB_NAME)-pgupgrade >/dev/null; \
	fi

.PHONY: db-start
db-start: db-upgrade ## start the database server
	@mkdir -p testdata/postgres
	docker run --rm --name $(DB_NAME)-postgres -v $(shell pwd)/testdata:/testdata \
		-v $(shell pwd)/testdata/postgres:/var/lib/postgresql \
		-e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=$(DB_NAME) -d -p $(DB_PORT):5432 postgres:18

.PHONY: db-stop
db-stop: ## stop the database server
	docker stop $(DB_NAME)-postgres

.PHONY: migrate
migrate: ## run all new database migrations
	@echo "Running all new database migrations..."
	@$(MIGRATE) -verbose up

.PHONY: migrate-down
migrate-down: ## revert database to the last migration step
	@echo "Reverting database to the last migration step..."
	@$(MIGRATE) -verbose down 1

.PHONY: migrate-new
migrate-new: ## create a new database migration
	@read -p "Enter the name of the new migration: " name; \
	$(MIGRATE) create -ext sql -dir /migrations/ "$$(echo "$$name" | tr ' ' '_')"

.PHONY: migrate-force
migrate-force: ## forces migrate version but doesn't run migration
	@read -p "Enter the version to force the migration to: " version; \
	$(MIGRATE) force "$$version"

.PHONY: migrate-reset
migrate-reset: ## reset database and re-run all migrations
	@echo "Resetting database..."
	@$(MIGRATE) -verbose drop -f
	@echo "Running all database migrations..."
	@$(MIGRATE) -verbose up
