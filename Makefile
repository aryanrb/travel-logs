.PHONY: watch generate migrate rollback new tidy run test test-db vapid-keys

include .env

tidy:
	go mod tidy

generate:
	go tool sqlc generate

migrate:
	POSTGRESQL_URL="$(POSTGRESQL_URL)" go tool tern migrate --migrations migrations/

rollback:
	POSTGRESQL_URL="$(POSTGRESQL_URL)" go tool tern migrate --migrations migrations/ --destination $(dest)

new:
	TERN_MIGRATIONS="migrations" go tool tern new $(name)

run:
	go run .

# Prints a new web push key pair. Generate once per environment and keep it.
vapid-keys:
	go run ./cmd/vapidkeys

test:
	go test ./...

# Runs every test, DB integration tests included, on a throwaway local Postgres.
# Never point TEST_POSTGRESQL_URL at the live database.
TEST_DB_PORT ?= 55432
TEST_POSTGRESQL_URL := postgres://postgres:test@localhost:$(TEST_DB_PORT)/hike?sslmode=disable
test-db:
	@docker rm -f travel-logs-test-db >/dev/null 2>&1 || true
	docker run -d --rm --name travel-logs-test-db -e POSTGRES_PASSWORD=test -e POSTGRES_DB=hike -p $(TEST_DB_PORT):5432 postgres:17-alpine >/dev/null
	@until docker exec travel-logs-test-db pg_isready -U postgres -d hike >/dev/null 2>&1; do sleep 0.5; done; sleep 1
	POSTGRESQL_URL="$(TEST_POSTGRESQL_URL)" go tool tern migrate --migrations migrations/ >/dev/null
	TEST_POSTGRESQL_URL="$(TEST_POSTGRESQL_URL)" go test ./... -count=1; s=$$?; docker stop travel-logs-test-db >/dev/null; exit $$s

watch:
	@command -v air >/dev/null && air || echo "install air: go install github.com/air-verse/air@latest"
