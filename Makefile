.PHONY: build run test test-postgres vet fmt rulecheck check local-up local-down local-logs migrate local-reset seed

BINARY := bin/vidhya-service

# WSL/Linux often sets GOROOT=/usr/local/go to an older Go while the `go` on
# PATH is a newer toolchain — that mismatch causes:
#   compile: version "go1.24.5" does not match go tool version "go1.26.12"
# Unset GOROOT and let GOTOOLCHAIN=auto pick go.mod's toolchain (1.26.12).
GO_CMD = env -u GOROOT GOTOOLCHAIN=auto go

## Compile the service binary into ./bin.
build:
	$(GO_CMD) build -o $(BINARY) ./src

## Run the service directly with go run (reads ./.env if you `source .env` first).
run:
	$(GO_CMD) run ./src

## go vet ./...
vet:
	$(GO_CMD) vet ./...

## gofmt -l on the whole tree (fails if anything is unformatted).
fmt:
	gofmt -l .

## go test ./...
test:
	$(GO_CMD) test ./...

## The test suite on real Postgres with the Liquibase changelogs (needs Docker).
test-postgres:
	scripts/test-postgres.sh

## Scan the code against docs/engineering/RULES.md.
rulecheck:
	$(GO_CMD) run ./tools/rulecheck

## Everything CI runs (except govulncheck and the Postgres job): fmt, vet, rulecheck, tests.
check:
	@test -z "$$(gofmt -l src tools)" || (gofmt -l src tools; echo "run gofmt -w"; exit 1)
	$(GO_CMD) vet ./...
	$(GO_CMD) run ./tools/rulecheck
	$(GO_CMD) test ./...

## Start local Postgres + Redis (Kafka stays off; see docker-compose --profile kafka).
local-up:
	docker compose -f devops/local/docker-compose.yml --env-file devops/local/.env up -d postgres redis

## Stop and remove local containers (data volumes are preserved).
local-down:
	docker compose -f devops/local/docker-compose.yml --env-file devops/local/.env down

## Tail logs from all local containers.
local-logs:
	docker compose -f devops/local/docker-compose.yml --env-file devops/local/.env logs -f

## Apply SQL changelogs (sql/changelogs) to the local database via Liquibase.
migrate:
	docker compose -f devops/local/docker-compose.yml --env-file devops/local/.env up --build liquibase

## Danger: wipes the local Postgres volume so the next `local-up` starts fresh.
local-reset:
	docker compose -f devops/local/docker-compose.yml --env-file devops/local/.env down -v
