package mock

import (
	"context"

	"github.com/Toflex/directory_v2/internal/email"
)

func (m *mock) Send(ctx context.Context, payload email.MailPayload) error {
	return nil
}
