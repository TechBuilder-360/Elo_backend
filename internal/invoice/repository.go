package invoice

import (
	"context"

	"github.com/Toflex/directory_v2/ent"
)

type IRepository interface {
	CreateInvoice(ctx context.Context, inv *ent.Invoice) (*ent.Invoice, error)
	GetInvoiceByID(ctx context.Context, id string) (*ent.Invoice, error)
	GetInvoiceByIDWithLock(ctx context.Context, tx *ent.Tx, id string) (*ent.Invoice, error)
	GetInvoiceByReference(ctx context.Context, ref string) (*ent.Invoice, error)
	GetOutstandingInvoices(ctx context.Context, recipientOwnerID string, currencyCode *string) ([]*ent.Invoice, error)
	QueryInvoices(ctx context.Context, filter *InvoiceFilter) ([]*ent.Invoice, error)
	UpdateInvoice(ctx context.Context, id string, updater func(*ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne) (*ent.Invoice, error)
	UpdateInvoiceWithTx(ctx context.Context, tx *ent.Tx, id string, updater func(*ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne) (*ent.Invoice, error)
	WithTransaction(tx *ent.Tx) IRepository
}
