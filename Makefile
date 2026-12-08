.PHONY: migrate run generate generate-proto test test-integration lint

migrate:
	@set -a; . ./.env; set +a; go tool goose -dir ./migrations postgres "$$DATABASE_URL" up

run:
	@set -a; . ./.env; set +a; go run ./cmd/trip-service

generate: generate-proto
	go tool oapi-codegen -config oapi-codegen.yaml contracts/openapi/trip-service.openapi.yaml
	go generate ./internal/usecase/... ./internal/http/trip/... ./internal/grpc/trip/... ./internal/infra/kafka/... ./internal/consumer/tripcommands/...

test:
	go test -race -cover ./...

test-integration:
	@set -a; . ./.env; set +a; go test -tags=integration -race -cover ./...

lint:
	golangci-lint run ./...
generate-proto:
	@set -eu; \
	tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT; \
	go build -o "$$tmp/protoc-gen-go" google.golang.org/protobuf/cmd/protoc-gen-go; \
	go build -o "$$tmp/protoc-gen-go-grpc" google.golang.org/grpc/cmd/protoc-gen-go-grpc; \
	PATH="$$tmp:$$PATH" protoc \
		-I contracts/proto \
		--go_out=internal/generated \
		--go_opt=paths=source_relative \
		--go_opt=Mpush/v1/push.proto=github.com/MrCat212/template/internal/generated/push/v1 \
		--go-grpc_out=internal/generated \
		--go-grpc_opt=paths=source_relative \
		--go-grpc_opt=Mpush/v1/push.proto=github.com/MrCat212/template/internal/generated/push/v1 \
		contracts/proto/trip/v1/trip_service.proto \
		contracts/proto/push/v1/push.proto
