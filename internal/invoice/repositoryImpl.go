package invoice

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"github.com/Toflex/directory_v2/ent"
	entinvoice "github.com/Toflex/directory_v2/ent/invoice"
)

type repository struct {
	db *ent.Client
}

func NewRepository(db *ent.Client) IRepository {
	return &repository{db: db}
}

func (r *repository) WithTransaction(tx *ent.Tx) IRepository {
	if tx == nil {
		return r
	}
	return &repository{db: tx.Client()}
}

func (r *repository) CreateInvoice(ctx context.Context, inv *ent.Invoice) (*ent.Invoice, error) {
	creator := r.db.Invoice.Create().
		SetReference(inv.Reference).
		SetStatus(entinvoice.Status(inv.Status)).
		SetPaymentStatus(entinvoice.PaymentStatus(inv.PaymentStatus)).
		SetFulfillmentStatus(entinvoice.FulfillmentStatus(inv.FulfillmentStatus)).
		SetAmount(inv.Amount).
		SetCurrency(inv.Currency).
		SetInvoicerOwnerID(inv.InvoicerOwnerID).
		SetRecipientEmail(inv.RecipientEmail).
		SetRecipientName(inv.RecipientName).
		SetTitle(inv.Title).
		SetDescription(inv.Description).
		SetTerms(inv.Terms).
		SetMobilizationPercentage(inv.MobilizationPercentage).
		SetCancellationFeePercentage(inv.CancellationFeePercentage).
		SetPaidAmount(inv.PaidAmount).
		SetMobilizationAmount(inv.MobilizationAmount).
		SetHoldingAmount(inv.HoldingAmount).
		SetRefundedAmount(inv.RefundedAmount).
		SetSettledAmount(inv.SettledAmount).
		SetCancellationFeeAmount(inv.CancellationFeeAmount).
		SetInvoicerConfirmed(inv.InvoicerConfirmed).
		SetCustomerConfirmed(inv.CustomerConfirmed).
		SetCustomerDisputed(inv.CustomerDisputed).
		SetItems(inv.Items)

	if inv.RecipientOwnerID != nil && *inv.RecipientOwnerID != "" {
		creator.SetRecipientOwnerID(*inv.RecipientOwnerID)
	}
	if inv.DueAt != nil {
		creator.SetDueAt(*inv.DueAt)
	}

	return creator.Save(ctx)
}

func (r *repository) GetInvoiceByID(ctx context.Context, id string) (*ent.Invoice, error) {
	inv, err := r.db.Invoice.Query().
		Where(entinvoice.IDEQ(id)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return inv, nil
}

func (r *repository) GetInvoiceByIDWithLock(ctx context.Context, tx *ent.Tx, id string) (*ent.Invoice, error) {
	client := r.db
	if tx != nil {
		client = tx.Client()
	}

	inv, err := client.Invoice.Query().
		Where(entinvoice.IDEQ(id)).
		ForUpdate(sql.WithLockAction(sql.NoWait)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return inv, nil
}

func (r *repository) GetInvoiceByReference(ctx context.Context, ref string) (*ent.Invoice, error) {
	inv, err := r.db.Invoice.Query().
		Where(entinvoice.ReferenceEQ(ref)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return inv, nil
}

func (r *repository) GetOutstandingInvoices(ctx context.Context, recipientOwnerID string, currencyCode *string) ([]*ent.Invoice, error) {
	q := r.db.Invoice.Query().
		Where(
			entinvoice.RecipientOwnerIDEQ(recipientOwnerID),
			entinvoice.PaymentStatusEQ(entinvoice.PaymentStatusUNPAID),
			entinvoice.StatusEQ(entinvoice.StatusPENDING),
		)
	if currencyCode != nil && *currencyCode != "" {
		q.Where(entinvoice.CurrencyEQ(*currencyCode))
	}
	q.Order(ent.Desc(entinvoice.FieldCreatedAt))
	return q.All(ctx)
}

func (r *repository) QueryInvoices(ctx context.Context, filter *InvoiceFilter) ([]*ent.Invoice, error) {
	q := r.db.Invoice.Query()
	if filter != nil {
		if filter.InvoicerOwnerID != nil && *filter.InvoicerOwnerID != "" {
			q.Where(entinvoice.InvoicerOwnerIDEQ(*filter.InvoicerOwnerID))
		}
		if filter.RecipientOwnerID != nil && *filter.RecipientOwnerID != "" {
			q.Where(entinvoice.RecipientOwnerIDEQ(*filter.RecipientOwnerID))
		}
		if filter.PaymentStatus != nil && *filter.PaymentStatus != "" {
			q.Where(entinvoice.PaymentStatusEQ(entinvoice.PaymentStatus(*filter.PaymentStatus)))
		}
		if filter.FulfillmentStatus != nil && *filter.FulfillmentStatus != "" {
			q.Where(entinvoice.FulfillmentStatusEQ(entinvoice.FulfillmentStatus(*filter.FulfillmentStatus)))
		}
		if filter.Currency != nil && *filter.Currency != "" {
			q.Where(entinvoice.CurrencyEQ(*filter.Currency))
		}
	}
	q.Order(ent.Desc(entinvoice.FieldCreatedAt))
	return q.All(ctx)
}

func (r *repository) UpdateInvoice(ctx context.Context, id string, updater func(*ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne) (*ent.Invoice, error) {
	u := r.db.Invoice.UpdateOneID(id)
	u = updater(u)
	return u.Save(ctx)
}

func (r *repository) UpdateInvoiceWithTx(ctx context.Context, tx *ent.Tx, id string, updater func(*ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne) (*ent.Invoice, error) {
	client := r.db
	if tx != nil {
		client = tx.Client()
	}
	u := client.Invoice.UpdateOneID(id)
	u = updater(u)
	return u.Save(ctx)
}
