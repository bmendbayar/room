ENV = set -a; . ./.env; set +a

.PHONY: up stop run seed test

up:
	docker compose up -d

stop:
	docker compose stop

run:
	$(ENV); go run ./cmd/room

seed:
	$(ENV); go run ./cmd/demo seed

test:
	$(ENV); go test ./... -count=1
