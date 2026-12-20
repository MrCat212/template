//go:generate go tool mockgen -source ${GOFILE} -destination inbox_mocks_test.go -package ${GOPACKAGE}_test

package create

import (
	"context"

	"github.com/google/uuid"
)

type commandInbox interface {
	Claim(ctx context.Context, commandID, tripID uuid.UUID) (bool, error)
}
