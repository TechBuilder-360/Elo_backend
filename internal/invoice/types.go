package invoice

import (
	"time"

	"github.com/Toflex/directory_v2/ent"
	"github.com/Toflex/directory_v2/ent/schema"
)

type Status string
type PaymentStatus string
type FulfillmentStatus string

const (
	StatusPending           Status = "PENDING"
	StatusPaid              Status = "PAID"
	StatusFailed            Status = "FAILED"
	StatusVoid              Status = "VOID"
	StatusRefunded          Status = "REFUNDED"
	StatusPartiallyRefunded Status = "PARTIALLY_REFUNDED"
	StatusCancelled         Status = "CANCELLED"

	PaymentStatusUnpaid            PaymentStatus = "UNPAID"
	PaymentStatusPaid              PaymentStatus = "PAID"
	PaymentStatusPartiallyRefunded PaymentStatus = "PARTIALLY_REFUNDED"
	PaymentStatusRefunded          PaymentStatus = "REFUNDED"
	PaymentStatusCancelled         PaymentStatus = "CANCELLED"

	FulfillmentPendingPayment FulfillmentStatus = "PENDING_PAYMENT"
	FulfillmentInProgress     FulfillmentStatus = "IN_PROGRESS"
	FulfillmentCompleted      FulfillmentStatus = "COMPLETED"
	FulfillmentDisputed       FulfillmentStatus = "DISPUTED"
	FulfillmentResolved       FulfillmentStatus = "RESOLVED"
	FulfillmentCancelled      FulfillmentStatus = "CANCELLED"

	ItemStatusPending   = "PENDING"
	ItemStatusCompleted = "COMPLETED"
	ItemStatusUndone    = "UNDONE"
)

type CreateInvoiceItem struct {
	Description string `json:"description"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int64  `json:"unit_price"`
}

type CreateInvoicePayload struct {
	InvoicerOwnerID           string              `json:"invoicer_owner_id"`
	RecipientOwnerID          *string             `json:"recipient_owner_id"`
	RecipientEmail            string              `json:"recipient_email"`
	RecipientName             string              `json:"recipient_name"`
	Title                     string              `json:"title"`
	Description               string              `json:"description"`
	Currency                  string              `json:"currency"`
	Terms                     string              `json:"terms"`
	MobilizationPercentage    int                 `json:"mobilization_percentage"`
	CancellationFeePercentage int                 `json:"cancellation_fee_percentage"`
	DueAt                     *time.Time          `json:"due_at"`
	Items                     []CreateInvoiceItem `json:"items"`
}

type PayInvoicePayload struct {
	InvoiceID    string `json:"invoice_id"`
	PayerOwnerID string `json:"payer_owner_id"`
	WalletType   string `json:"wallet_type"` // e.g. "USER", "BUSINESS", "DEFAULT"
}

type ConfirmFulfillmentPayload struct {
	InvoiceID       string `json:"invoice_id"`
	ConfirmerOwnerID string `json:"confirmer_owner_id"`
}

type CancelByBusinessPayload struct {
	InvoiceID       string `json:"invoice_id"`
	InvoicerOwnerID string `json:"invoicer_owner_id"`
	Reason          string `json:"reason"`
}

type CancelByCustomerPayload struct {
	InvoiceID       string `json:"invoice_id"`
	CustomerOwnerID string `json:"customer_owner_id"`
	Reason          string `json:"reason"`
}

type PartialCompletionPayload struct {
	InvoiceID        string   `json:"invoice_id"`
	CallerOwnerID    string   `json:"caller_owner_id"`
	CompletedItemIDs []string `json:"completed_item_ids"`
	UndoneItemIDs    []string `json:"undone_item_ids"`
}

type RaiseConcernPayload struct {
	InvoiceID       string `json:"invoice_id"`
	CustomerOwnerID string `json:"customer_owner_id"`
	Reason          string `json:"reason"`
}

type AdminResolvePayload struct {
	InvoiceID               string `json:"invoice_id"`
	AdminUserID             string `json:"admin_user_id"`
	RefundToCustomerAmount  int64  `json:"refund_to_customer_amount"`
	ReleaseToInvoicerAmount int64  `json:"release_to_invoicer_amount"`
	ResolutionNotes         string `json:"resolution_notes"`
}

type InvoiceFilter struct {
	InvoicerOwnerID   *string
	RecipientOwnerID  *string
	PaymentStatus     *string
	FulfillmentStatus *string
	Currency          *string
}

type InvoiceItemResponse struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int64  `json:"unit_price"`
	TotalAmount int64  `json:"total_amount"`
	Status      string `json:"status"`
}

type InvoiceResponse struct {
	ID                        string                `json:"id"`
	Reference                 string                `json:"reference"`
	Status                    string                `json:"status"`
	PaymentStatus             string                `json:"payment_status"`
	FulfillmentStatus         string                `json:"fulfillment_status"`
	Amount                    int64                 `json:"amount"`
	Currency                  string                `json:"currency"`
	InvoicerOwnerID           string                `json:"invoicer_owner_id"`
	RecipientOwnerID          *string               `json:"recipient_owner_id,omitempty"`
	RecipientEmail            string                `json:"recipient_email"`
	RecipientName             string                `json:"recipient_name"`
	Title                     string                `json:"title"`
	Description               string                `json:"description"`
	Terms                     string                `json:"terms"`
	MobilizationPercentage    int                   `json:"mobilization_percentage"`
	CancellationFeePercentage int                   `json:"cancellation_fee_percentage"`
	PaidAmount                int64                 `json:"paid_amount"`
	MobilizationAmount        int64                 `json:"mobilization_amount"`
	HoldingAmount             int64                 `json:"holding_amount"`
	RefundedAmount            int64                 `json:"refunded_amount"`
	SettledAmount             int64                 `json:"settled_amount"`
	CancellationFeeAmount     int64                 `json:"cancellation_fee_amount"`
	InvoicerConfirmed         bool                  `json:"invoicer_confirmed"`
	InvoicerConfirmedAt       *time.Time            `json:"invoicer_confirmed_at,omitempty"`
	CustomerConfirmed         bool                  `json:"customer_confirmed"`
	CustomerConfirmedAt       *time.Time            `json:"customer_confirmed_at,omitempty"`
	CustomerDisputed          bool                  `json:"customer_disputed"`
	CustomerDisputeReason     *string               `json:"customer_dispute_reason,omitempty"`
	CustomerDisputedAt        *time.Time            `json:"customer_disputed_at,omitempty"`
	GracePeriodExpiresAt      *time.Time            `json:"grace_period_expires_at,omitempty"`
	DisputePeriodExpiresAt    *time.Time            `json:"dispute_period_expires_at,omitempty"`
	AdminResolution           *string               `json:"admin_resolution,omitempty"`
	WorkflowID                *string               `json:"workflow_id,omitempty"`
	Items                     []InvoiceItemResponse `json:"items"`
	DueAt                     *time.Time            `json:"due_at,omitempty"`
	PaidAt                    *time.Time            `json:"paid_at,omitempty"`
	CompletedAt               *time.Time            `json:"completed_at,omitempty"`
	CancelledAt               *time.Time            `json:"cancelled_at,omitempty"`
	CreatedAt                 time.Time             `json:"created_at"`
	UpdatedAt                 time.Time             `json:"updated_at"`
}

func FromEntInvoice(inv *ent.Invoice) *InvoiceResponse {
	if inv == nil {
		return nil
	}

	items := make([]InvoiceItemResponse, 0, len(inv.Items))
	for _, it := range inv.Items {
		items = append(items, InvoiceItemResponse{
			ID:          it.ID,
			Description: it.Description,
			Quantity:    it.Quantity,
			UnitPrice:   it.UnitPrice,
			TotalAmount: it.TotalAmount,
			Status:      it.Status,
		})
	}

	var recipientOwnerID *string
	if inv.RecipientOwnerID != nil && *inv.RecipientOwnerID != "" {
		recipientOwnerID = inv.RecipientOwnerID
	}

	var disputeReason *string
	if inv.CustomerDisputeReason != "" {
		disputeReason = &inv.CustomerDisputeReason
	}

	var adminRes *string
	if inv.AdminResolution != "" {
		adminRes = &inv.AdminResolution
	}

	var wfID *string
	if inv.WorkflowID != "" {
		wfID = &inv.WorkflowID
	}

	return &InvoiceResponse{
		ID:                        inv.ID,
		Reference:                 inv.Reference,
		Status:                    string(inv.Status),
		PaymentStatus:             string(inv.PaymentStatus),
		FulfillmentStatus:         string(inv.FulfillmentStatus),
		Amount:                    inv.Amount,
		Currency:                  inv.Currency,
		InvoicerOwnerID:           inv.InvoicerOwnerID,
		RecipientOwnerID:          recipientOwnerID,
		RecipientEmail:            inv.RecipientEmail,
		RecipientName:             inv.RecipientName,
		Title:                     inv.Title,
		Description:               inv.Description,
		Terms:                     inv.Terms,
		MobilizationPercentage:    inv.MobilizationPercentage,
		CancellationFeePercentage: inv.CancellationFeePercentage,
		PaidAmount:                inv.PaidAmount,
		MobilizationAmount:        inv.MobilizationAmount,
		HoldingAmount:             inv.HoldingAmount,
		RefundedAmount:            inv.RefundedAmount,
		SettledAmount:             inv.SettledAmount,
		CancellationFeeAmount:     inv.CancellationFeeAmount,
		InvoicerConfirmed:         inv.InvoicerConfirmed,
		InvoicerConfirmedAt:       inv.InvoicerConfirmedAt,
		CustomerConfirmed:         inv.CustomerConfirmed,
		CustomerConfirmedAt:       inv.CustomerConfirmedAt,
		CustomerDisputed:          inv.CustomerDisputed,
		CustomerDisputeReason:     disputeReason,
		CustomerDisputedAt:        inv.CustomerDisputedAt,
		GracePeriodExpiresAt:      inv.GracePeriodExpiresAt,
		DisputePeriodExpiresAt:    inv.DisputePeriodExpiresAt,
		AdminResolution:           adminRes,
		WorkflowID:                wfID,
		Items:                     items,
		DueAt:                     inv.DueAt,
		PaidAt:                    inv.PaidAt,
		CompletedAt:               inv.CompletedAt,
		CancelledAt:               inv.CancelledAt,
		CreatedAt:                 inv.CreatedAt,
		UpdatedAt:                 inv.UpdatedAt,
	}
}

func ToEntItems(items []CreateInvoiceItem) []schema.InvoiceItem {
	result := make([]schema.InvoiceItem, 0, len(items))
	for _, it := range items {
		result = append(result, schema.InvoiceItem{
			Description: it.Description,
			Quantity:    it.Quantity,
			UnitPrice:   it.UnitPrice,
			TotalAmount: it.UnitPrice * int64(it.Quantity),
			Status:      ItemStatusPending,
		})
	}
	return result
}
