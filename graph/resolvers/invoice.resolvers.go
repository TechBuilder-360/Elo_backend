package resolver

import (
	"context"
	"time"

	"github.com/Toflex/directory_v2/graph/model"
	"github.com/Toflex/directory_v2/internal/invoice"
)

// GenerateInvoice is the resolver for the generate_invoice field.
func (r *mutationResolver) GenerateInvoice(ctx context.Context, input model.CreateInvoiceInput) (*model.InvoiceDetail, error) {
	items := make([]invoice.CreateInvoiceItem, 0, len(input.Items))
	for _, it := range input.Items {
		items = append(items, invoice.CreateInvoiceItem{
			Description: it.Description,
			Quantity:    int(it.Quantity),
			UnitPrice:   int64(it.UnitPrice * 100.0),
		})
	}

	var dueAt *time.Time
	if input.DueAt != nil {
		t, err := time.Parse(time.RFC3339, *input.DueAt)
		if err == nil {
			dueAt = &t
		}
	}

	mobPercent := 0
	if input.MobilizationPercentage != nil {
		mobPercent = int(*input.MobilizationPercentage)
	}

	cancelPercent := 5
	if input.CancellationFeePercentage != nil {
		cancelPercent = int(*input.CancellationFeePercentage)
	}

	desc := ""
	if input.Description != nil {
		desc = *input.Description
	}

	terms := ""
	if input.Terms != nil {
		terms = *input.Terms
	}

	payload := &invoice.CreateInvoicePayload{
		InvoicerOwnerID:           input.InvoicerOwnerID,
		RecipientOwnerID:          input.RecipientOwnerID,
		RecipientEmail:            input.RecipientEmail,
		RecipientName:             input.RecipientName,
		Title:                     input.Title,
		Description:               desc,
		Terms:                     terms,
		Currency:                  input.Currency,
		MobilizationPercentage:    mobPercent,
		CancellationFeePercentage: cancelPercent,
		DueAt:                     dueAt,
		Items:                     items,
	}

	inv, err := r.Services.InvoiceService.CreateInvoice(ctx, payload)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// SendInvoiceEmail is the resolver for the send_invoice_email field.
func (r *mutationResolver) SendInvoiceEmail(ctx context.Context, invoiceID string) (bool, error) {
	err := r.Services.InvoiceService.SendInvoiceEmail(ctx, invoiceID)
	if err != nil {
		return false, err
	}
	return true, nil
}

// PayInvoice is the resolver for the pay_invoice field.
func (r *mutationResolver) PayInvoice(ctx context.Context, input model.PayInvoiceInput) (*model.InvoiceDetail, error) {
	walletType := "DEFAULT"
	if input.WalletType != nil && *input.WalletType != "" {
		walletType = *input.WalletType
	}

	payload := &invoice.PayInvoicePayload{
		InvoiceID:    input.InvoiceID,
		PayerOwnerID: input.PayerOwnerID,
		WalletType:   walletType,
	}

	inv, err := r.Services.InvoiceService.PayInvoice(ctx, payload)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// ConfirmInvoiceFulfillment is the resolver for the confirm_invoice_fulfillment field.
func (r *mutationResolver) ConfirmInvoiceFulfillment(ctx context.Context, input model.ConfirmInvoiceFulfillmentInput) (*model.InvoiceDetail, error) {
	payload := &invoice.ConfirmFulfillmentPayload{
		InvoiceID:        input.InvoiceID,
		ConfirmerOwnerID: input.ConfirmerOwnerID,
	}

	inv, err := r.Services.InvoiceService.ConfirmInvoiceFulfillment(ctx, payload)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// CancelInvoiceByBusiness is the resolver for the cancel_invoice_by_business field.
func (r *mutationResolver) CancelInvoiceByBusiness(ctx context.Context, input model.CancelInvoiceByBusinessInput) (*model.InvoiceDetail, error) {
	payload := &invoice.CancelByBusinessPayload{
		InvoiceID:       input.InvoiceID,
		InvoicerOwnerID: input.InvoicerOwnerID,
		Reason:          input.Reason,
	}

	inv, err := r.Services.InvoiceService.CancelInvoiceByBusiness(ctx, payload)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// CancelInvoiceByCustomer is the resolver for the cancel_invoice_by_customer field.
func (r *mutationResolver) CancelInvoiceByCustomer(ctx context.Context, input model.CancelInvoiceByCustomerInput) (*model.InvoiceDetail, error) {
	payload := &invoice.CancelByCustomerPayload{
		InvoiceID:       input.InvoiceID,
		CustomerOwnerID: input.CustomerOwnerID,
		Reason:          input.Reason,
	}

	inv, err := r.Services.InvoiceService.CancelInvoiceByCustomer(ctx, payload)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// SettlePartialInvoiceCompletion is the resolver for the settle_partial_invoice_completion field.
func (r *mutationResolver) SettlePartialInvoiceCompletion(ctx context.Context, input model.PartialInvoiceCompletionInput) (*model.InvoiceDetail, error) {
	payload := &invoice.PartialCompletionPayload{
		InvoiceID:        input.InvoiceID,
		CallerOwnerID:    input.CallerOwnerID,
		CompletedItemIDs: input.CompletedItemIds,
		UndoneItemIDs:    input.UndoneItemIds,
	}

	inv, err := r.Services.InvoiceService.SettlePartialCompletion(ctx, payload)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// RaiseInvoiceConcern is the resolver for the raise_invoice_concern field.
func (r *mutationResolver) RaiseInvoiceConcern(ctx context.Context, input model.RaiseInvoiceConcernInput) (*model.InvoiceDetail, error) {
	payload := &invoice.RaiseConcernPayload{
		InvoiceID:       input.InvoiceID,
		CustomerOwnerID: input.CustomerOwnerID,
		Reason:          input.Reason,
	}

	inv, err := r.Services.InvoiceService.RaiseConcern(ctx, payload)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// GetInvoice is the resolver for the get_invoice field.
func (r *queryResolver) GetInvoice(ctx context.Context, id string, callerOwnerID *string) (*model.InvoiceDetail, error) {
	callerID := ""
	if callerOwnerID != nil {
		callerID = *callerOwnerID
	}

	inv, err := r.Services.InvoiceService.GetInvoice(ctx, id, callerID)
	if err != nil {
		return nil, err
	}

	return toModelInvoiceDetail(inv), nil
}

// GetOutstandingInvoices is the resolver for the get_outstanding_invoices field.
func (r *queryResolver) GetOutstandingInvoices(ctx context.Context, recipientOwnerID string, currency *string) ([]*model.InvoiceDetail, error) {
	list, err := r.Services.InvoiceService.GetOutstandingInvoices(ctx, recipientOwnerID, currency)
	if err != nil {
		return nil, err
	}

	results := make([]*model.InvoiceDetail, 0, len(list))
	for _, inv := range list {
		results = append(results, toModelInvoiceDetail(inv))
	}
	return results, nil
}

// GetInvoices is the resolver for the get_invoices field.
func (r *queryResolver) GetInvoices(ctx context.Context, filter *model.InvoiceFilterInput) ([]*model.InvoiceDetail, error) {
	var invoiceFilter *invoice.InvoiceFilter
	if filter != nil {
		var pStatus *string
		if filter.PaymentStatus != nil {
			s := string(*filter.PaymentStatus)
			pStatus = &s
		}
		var fStatus *string
		if filter.FulfillmentStatus != nil {
			s := string(*filter.FulfillmentStatus)
			fStatus = &s
		}

		invoiceFilter = &invoice.InvoiceFilter{
			InvoicerOwnerID:   filter.InvoicerOwnerID,
			RecipientOwnerID:  filter.RecipientOwnerID,
			PaymentStatus:     pStatus,
			FulfillmentStatus: fStatus,
			Currency:          filter.Currency,
		}
	}

	list, err := r.Services.InvoiceService.GetInvoices(ctx, invoiceFilter)
	if err != nil {
		return nil, err
	}

	results := make([]*model.InvoiceDetail, 0, len(list))
	for _, inv := range list {
		results = append(results, toModelInvoiceDetail(inv))
	}
	return results, nil
}

func toModelInvoiceDetail(inv *invoice.InvoiceResponse) *model.InvoiceDetail {
	if inv == nil {
		return nil
	}

	items := make([]*model.InvoiceItem, 0, len(inv.Items))
	for _, it := range inv.Items {
		items = append(items, &model.InvoiceItem{
			ID:          it.ID,
			Description: it.Description,
			Quantity:    int32(it.Quantity),
			UnitPrice:   float64(it.UnitPrice) / 100.0,
			TotalAmount: float64(it.TotalAmount) / 100.0,
			Status:      it.Status,
		})
	}

	var title *string
	if inv.Title != "" {
		title = &inv.Title
	}
	var desc *string
	if inv.Description != "" {
		desc = &inv.Description
	}
	var terms *string
	if inv.Terms != "" {
		terms = &inv.Terms
	}

	var invoicerConfirmedAt *string
	if inv.InvoicerConfirmedAt != nil {
		s := inv.InvoicerConfirmedAt.Format(time.RFC3339)
		invoicerConfirmedAt = &s
	}

	var customerConfirmedAt *string
	if inv.CustomerConfirmedAt != nil {
		s := inv.CustomerConfirmedAt.Format(time.RFC3339)
		customerConfirmedAt = &s
	}

	var customerDisputedAt *string
	if inv.CustomerDisputedAt != nil {
		s := inv.CustomerDisputedAt.Format(time.RFC3339)
		customerDisputedAt = &s
	}

	var gracePeriodExpiresAt *string
	if inv.GracePeriodExpiresAt != nil {
		s := inv.GracePeriodExpiresAt.Format(time.RFC3339)
		gracePeriodExpiresAt = &s
	}

	var disputePeriodExpiresAt *string
	if inv.DisputePeriodExpiresAt != nil {
		s := inv.DisputePeriodExpiresAt.Format(time.RFC3339)
		disputePeriodExpiresAt = &s
	}

	var dueAt *string
	if inv.DueAt != nil {
		s := inv.DueAt.Format(time.RFC3339)
		dueAt = &s
	}

	var paidAt *string
	if inv.PaidAt != nil {
		s := inv.PaidAt.Format(time.RFC3339)
		paidAt = &s
	}

	var completedAt *string
	if inv.CompletedAt != nil {
		s := inv.CompletedAt.Format(time.RFC3339)
		completedAt = &s
	}

	var cancelledAt *string
	if inv.CancelledAt != nil {
		s := inv.CancelledAt.Format(time.RFC3339)
		cancelledAt = &s
	}

	return &model.InvoiceDetail{
		ID:                        inv.ID,
		Reference:                 inv.Reference,
		Status:                    model.InvoiceStatus(inv.Status),
		PaymentStatus:             model.InvoicePaymentStatus(inv.PaymentStatus),
		FulfillmentStatus:         model.InvoiceFulfillmentStatus(inv.FulfillmentStatus),
		Amount:                    float64(inv.Amount) / 100.0,
		Currency:                  inv.Currency,
		InvoicerOwnerID:           inv.InvoicerOwnerID,
		RecipientOwnerID:          inv.RecipientOwnerID,
		RecipientEmail:            inv.RecipientEmail,
		RecipientName:             inv.RecipientName,
		Title:                     title,
		Description:               desc,
		Terms:                     terms,
		MobilizationPercentage:    int32(inv.MobilizationPercentage),
		CancellationFeePercentage: int32(inv.CancellationFeePercentage),
		PaidAmount:                float64(inv.PaidAmount) / 100.0,
		MobilizationAmount:        float64(inv.MobilizationAmount) / 100.0,
		HoldingAmount:             float64(inv.HoldingAmount) / 100.0,
		RefundedAmount:            float64(inv.RefundedAmount) / 100.0,
		SettledAmount:             float64(inv.SettledAmount) / 100.0,
		CancellationFeeAmount:     float64(inv.CancellationFeeAmount) / 100.0,
		InvoicerConfirmed:         inv.InvoicerConfirmed,
		InvoicerConfirmedAt:       invoicerConfirmedAt,
		CustomerConfirmed:         inv.CustomerConfirmed,
		CustomerConfirmedAt:       customerConfirmedAt,
		CustomerDisputed:          inv.CustomerDisputed,
		CustomerDisputeReason:     inv.CustomerDisputeReason,
		CustomerDisputedAt:        customerDisputedAt,
		GracePeriodExpiresAt:      gracePeriodExpiresAt,
		DisputePeriodExpiresAt:    disputePeriodExpiresAt,
		AdminResolution:           inv.AdminResolution,
		Items:                     items,
		DueAt:                     dueAt,
		PaidAt:                    paidAt,
		CompletedAt:               completedAt,
		CancelledAt:               cancelledAt,
		CreatedAt:                 inv.CreatedAt.Format(time.RFC3339),
	}
}
