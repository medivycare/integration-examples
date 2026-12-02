# Tools are pinned and fetched on demand: nothing needs to be on your PATH
# except go, make and curl.
SQLC_VERSION  ?= v1.30.0
ATLAS_VERSION ?= v1.1.0

OS   := $(shell uname -s | tr A-Z a-z)
ARCH := $(shell uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')
SQLC  = go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)
ATLAS = .bin/atlas-$(ATLAS_VERSION)
DATABASE_PATH ?= store-sync.db

.PHONY: sqlc migrate-diff migrate migrate-check test check run-server run-sync

$(ATLAS):
	mkdir -p .bin
	curl -sSfL https://release.ariga.io/atlas/atlas-$(OS)-$(ARCH)-$(ATLAS_VERSION) -o $@
	chmod +x $@

# Regenerate internal/store from db/schema.sql + db/queries.
sqlc:
	$(SQLC) generate

# After editing db/schema.sql: make migrate-diff name=add_something
migrate-diff: $(ATLAS)
	$(ATLAS) migrate diff $(name) --env local

# Apply db/migrations to $(DATABASE_PATH) (created if missing).
migrate: $(ATLAS)
	$(ATLAS) migrate apply --env local --url "sqlite://$(DATABASE_PATH)"

# CI drift checks: migrations valid, schema.sql has no un-migrated change,
# generated sqlc code is up to date, migrations apply to an empty database.
migrate-check: $(ATLAS)
	$(ATLAS) migrate validate --env local
	$(ATLAS) migrate diff drift_check --env local 2>&1 | tee /dev/stderr | grep -q "no changes to be made"
	rm -f .check.db && $(ATLAS) migrate apply --env local --url "sqlite://.check.db" && rm -f .check.db
	$(SQLC) generate
	test -z "$$(git status --porcelain -- internal/store db/migrations)" || { echo "generated code or migrations are out of sync with db/: commit them"; exit 1; }

test:
	go vet ./...
	test -z "$$(gofmt -l .)"
	go test ./...

check: migrate-check test

run-server:
	go run ./cmd/server

run-sync:
	go run ./cmd/sync
