package invoice

import (
	"context"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/Toflex/directory_v2/ent"
	entinvoice "github.com/Toflex/directory_v2/ent/invoice"
	"github.com/Toflex/directory_v2/ent/schema"
	"github.com/Toflex/directory_v2/ent/transaction"
	"github.com/Toflex/directory_v2/internal/currency"
	"github.com/Toflex/directory_v2/internal/email"
	"github.com/Toflex/directory_v2/internal/wallet"
	"github.com/Toflex/directory_v2/pkg/errors"
	"github.com/Toflex/directory_v2/pkg/log"
	"github.com/Toflex/directory_v2/pkg/pdf"
	"github.com/Toflex/directory_v2/pkg/types"
	"github.com/Toflex/directory_v2/pkg/util"
	"github.com/google/uuid"
	"github.com/samber/do/v2"
	"go.temporal.io/sdk/client"
)

type IService interface {
	CreateInvoice(ctx context.Context, payload *CreateInvoicePayload) (*InvoiceResponse, error)
	GetInvoice(ctx context.Context, id string, callerOwnerID string) (*InvoiceResponse, error)
	GetOutstandingInvoices(ctx context.Context, recipientOwnerID string, currencyCode *string) ([]*InvoiceResponse, error)
	GetInvoices(ctx context.Context, filter *InvoiceFilter) ([]*InvoiceResponse, error)
	SendInvoiceEmail(ctx context.Context, invoiceID string) error
	PayInvoice(ctx context.Context, payload *PayInvoicePayload) (*InvoiceResponse, error)
	ConfirmInvoiceFulfillment(ctx context.Context, payload *ConfirmFulfillmentPayload) (*InvoiceResponse, error)
	CancelInvoiceByBusiness(ctx context.Context, payload *CancelByBusinessPayload) (*InvoiceResponse, error)
	CancelInvoiceByCustomer(ctx context.Context, payload *CancelByCustomerPayload) (*InvoiceResponse, error)
	SettlePartialCompletion(ctx context.Context, payload *PartialCompletionPayload) (*InvoiceResponse, error)
	RaiseConcern(ctx context.Context, payload *RaiseConcernPayload) (*InvoiceResponse, error)
	ResolveDisputeByAdmin(ctx context.Context, payload *AdminResolvePayload) (*InvoiceResponse, error)
	ProcessGracePeriodExpiration(ctx context.Context, invoiceID string) (*InvoiceResponse, error)
}

type service struct {
	db              *ent.Client
	repo            IRepository
	walletService   wallet.IService
	currencyService currency.IService
	temporalClient  client.Client
}

func NewService(i do.Injector) IService {
	db := do.MustInvoke[*ent.Client](i)
	walService := do.MustInvoke[wallet.IService](i)
	curService := do.MustInvoke[currency.IService](i)

	var tc client.Client
	if c, err := do.Invoke[client.Client](i); err == nil {
		tc = c
	}

	return &service{
		db:              db,
		repo:            NewRepository(db),
		walletService:   walService,
		currencyService: curService,
		temporalClient:  tc,
	}
}

// Helper constructor for testing with custom dependencies
func NewTestService(db *ent.Client, repo IRepository, wal wallet.IService, cur currency.IService, tc client.Client) IService {
	return &service{
		db:              db,
		repo:            repo,
		walletService:   wal,
		currencyService: cur,
		temporalClient:  tc,
	}
}

func getRecipientOwnerID(inv *ent.Invoice) string {
	if inv != nil && inv.RecipientOwnerID != nil {
		return *inv.RecipientOwnerID
	}
	return ""
}

func (s *service) CreateInvoice(ctx context.Context, payload *CreateInvoicePayload) (*InvoiceResponse, error) {
	logger := log.LoggerInContext(ctx)

	if payload.InvoicerOwnerID == "" {
		return nil, errors.New(errors.ErrInvalidInput, "invoicer owner ID is required")
	}
	if payload.RecipientEmail == "" {
		return nil, errors.New(errors.ErrInvalidInput, "recipient email is required")
	}
	if len(payload.Items) == 0 {
		return nil, errors.New(errors.ErrInvalidInput, "at least one invoice item is required")
	}
	if payload.Currency == "" {
		payload.Currency = "NGN"
	}
	if payload.MobilizationPercentage < 0 || payload.MobilizationPercentage > 100 {
		return nil, errors.New(errors.ErrInvalidInput, "mobilization percentage must be between 0 and 100")
	}
	if payload.CancellationFeePercentage < 0 || payload.CancellationFeePercentage > 100 {
		return nil, errors.New(errors.ErrInvalidInput, "cancellation fee percentage must be between 0 and 100")
	}

	// Calculate item totals and invoice total amount
	var totalAmount int64
	items := make([]schema.InvoiceItem, 0, len(payload.Items))
	for _, it := range payload.Items {
		if it.Quantity <= 0 {
			it.Quantity = 1
		}
		if it.UnitPrice < 0 {
			return nil, errors.New(errors.ErrInvalidInput, "item unit price cannot be negative")
		}
		itemTotal := it.UnitPrice * int64(it.Quantity)
		totalAmount += itemTotal

		items = append(items, schema.InvoiceItem{
			ID:          uuid.NewString(),
			Description: it.Description,
			Quantity:    it.Quantity,
			UnitPrice:   it.UnitPrice,
			TotalAmount: itemTotal,
			Status:      ItemStatusPending,
		})
	}

	ref := fmt.Sprintf("INV-%s-%s", time.Now().Format("20060102"), util.GenerateRandomString(6))

	var recipientOwnerID *string
	if payload.RecipientOwnerID != nil && *payload.RecipientOwnerID != "" {
		recipientOwnerID = payload.RecipientOwnerID
	}

	invEntity := &ent.Invoice{
		Reference:                 ref,
		Status:                    entinvoice.Status(StatusPending),
		PaymentStatus:             entinvoice.PaymentStatus(PaymentStatusUnpaid),
		FulfillmentStatus:         entinvoice.FulfillmentStatus(FulfillmentPendingPayment),
		Amount:                    totalAmount,
		Currency:                  payload.Currency,
		InvoicerOwnerID:           payload.InvoicerOwnerID,
		RecipientOwnerID:          recipientOwnerID,
		RecipientEmail:            payload.RecipientEmail,
		RecipientName:             payload.RecipientName,
		Title:                     payload.Title,
		Description:               payload.Description,
		Terms:                     payload.Terms,
		MobilizationPercentage:    payload.MobilizationPercentage,
		CancellationFeePercentage: payload.CancellationFeePercentage,
		Items:                     items,
		DueAt:                     payload.DueAt,
	}

	created, err := s.repo.CreateInvoice(ctx, invEntity)
	if err != nil {
		logger.WithError(err).Error("failed to create invoice record")
		return nil, errors.New(errors.ErrFailed, "failed to create invoice")
	}

	resp := FromEntInvoice(created)

	// Send invoice email asynchronously with PDF attached
	go func() {
		bgCtx := context.Background()
		if err := s.SendInvoiceEmail(bgCtx, created.ID); err != nil {
			log.LoggerInContext(bgCtx).WithError(err).Warning("background invoice email delivery failed")
		}
	}()

	return resp, nil
}

func (s *service) GetInvoice(ctx context.Context, id string, callerOwnerID string) (*InvoiceResponse, error) {
	inv, err := s.repo.GetInvoiceByID(ctx, id)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to query invoice")
	}
	if inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if callerOwnerID != "" && inv.InvoicerOwnerID != callerOwnerID && getRecipientOwnerID(inv) != callerOwnerID {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	return FromEntInvoice(inv), nil
}

func (s *service) GetOutstandingInvoices(ctx context.Context, recipientOwnerID string, currencyCode *string) ([]*InvoiceResponse, error) {
	list, err := s.repo.GetOutstandingInvoices(ctx, recipientOwnerID, currencyCode)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to query outstanding invoices")
	}

	results := make([]*InvoiceResponse, 0, len(list))
	for _, inv := range list {
		results = append(results, FromEntInvoice(inv))
	}
	return results, nil
}

func (s *service) GetInvoices(ctx context.Context, filter *InvoiceFilter) ([]*InvoiceResponse, error) {
	list, err := s.repo.QueryInvoices(ctx, filter)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to query invoices")
	}

	results := make([]*InvoiceResponse, 0, len(list))
	for _, inv := range list {
		results = append(results, FromEntInvoice(inv))
	}
	return results, nil
}

func (s *service) SendInvoiceEmail(ctx context.Context, invoiceID string) error {
	logger := log.LoggerInContext(ctx)

	inv, err := s.repo.GetInvoiceByID(ctx, invoiceID)
	if err != nil || inv == nil {
		logger.WithError(err).Error("invoice not found for email delivery")
		return errors.New(errors.ErrNotFound, "invoice not found")
	}

	pdfData := s.buildPDFData(inv)
	pdfBytes, err := pdf.GenerateInvoicePDF(pdfData)
	if err != nil {
		logger.WithError(err).Error("failed to generate invoice PDF")
		return errors.New(errors.ErrFailed, "failed to generate invoice PDF")
	}

	pdfBase64 := base64.StdEncoding.EncodeToString(pdfBytes)

	emailPayload := email.InvoiceEmailPayload{
		ToMail:              inv.RecipientEmail,
		ToName:              inv.RecipientName,
		InvoicerName:        inv.InvoicerOwnerID,
		InvoiceReference:    inv.Reference,
		Currency:            inv.Currency,
		TotalAmount:         fmt.Sprintf("%.2f", float64(inv.Amount)/100.0),
		MobilizationPercent: inv.MobilizationPercentage,
		PDFAttachmentBase64: pdfBase64,
	}

	return email.NewInvoiceEmailTask(emailPayload)
}

func (s *service) PayInvoice(ctx context.Context, payload *PayInvoicePayload) (*InvoiceResponse, error) {
	logger := log.LoggerInContext(ctx)

	tx, err := s.db.Tx(ctx)
	if err != nil {
		logger.WithError(err).Error("failed to start db transaction")
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, payload.InvoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if inv.PaymentStatus != entinvoice.PaymentStatusUNPAID {
		return nil, errors.New(errors.ErrInvalidInput, "invoice is already paid or cancelled")
	}

	if inv.InvoicerOwnerID == payload.PayerOwnerID {
		return nil, errors.New(errors.ErrInvalidInput, "invoicer cannot pay their own invoice")
	}

	walletType := payload.WalletType
	if walletType == "" {
		walletType = "DEFAULT"
	}

	payerWallet, err := s.walletService.ValidateWalletForDebit(ctx, &wallet.ValidateWalletPayload{
		DBTransaction: tx,
		OwnerID:       payload.PayerOwnerID,
		WalletType:    walletType,
		Currency:      types.CurrencyCode(inv.Currency),
	})
	if err != nil {
		logger.WithError(err).Error("failed to validate payer wallet")
		return nil, errors.New(errors.ErrFailed, "insufficient funds or invalid wallet")
	}

	if payerWallet.AvailableBalance < inv.Amount {
		return nil, errors.New(errors.ErrFailed, "insufficient available balance to pay invoice")
	}

	// Calculate mobilization and holding balance
	mobilizationAmount := (inv.Amount * int64(inv.MobilizationPercentage)) / 100
	holdingAmount := inv.Amount - mobilizationAmount

	now := time.Now()

	// 1. Debit Payer Wallet (Full Amount)
	payerTx, err := tx.Transaction.Create().
		SetReference(fmt.Sprintf("TXN-PAY-%s", util.GenerateRandomString(8))).
		SetType(transaction.TypePAYMENT).
		SetChannel(transaction.ChannelINTERNAL).
		SetStatus(transaction.StatusSUCCESS).
		SetCurrency(inv.Currency).
		SetAmount(inv.Amount).
		SetSummary(fmt.Sprintf("Payment for invoice %s", inv.Reference)).
		Save(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to record payment transaction")
	}

	err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
		OwnerID:         payload.PayerOwnerID,
		WalletType:      walletType,
		DebitAmount:     inv.Amount,
		Transaction:     payerTx,
		DBTransaction:   tx,
		AffectedBalance: wallet.AvailableBalance,
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to debit wallet for invoice payment")
	}

	// 2. Credit Invoicer Mobilization Amount (AvailableBalance)
	if mobilizationAmount > 0 {
		mobTx, err := tx.Transaction.Create().
			SetReference(fmt.Sprintf("TXN-MOB-%s", util.GenerateRandomString(8))).
			SetType(transaction.TypePAYMENT).
			SetChannel(transaction.ChannelINTERNAL).
			SetStatus(transaction.StatusSUCCESS).
			SetCurrency(inv.Currency).
			SetAmount(mobilizationAmount).
			SetSummary(fmt.Sprintf("Invoice %s mobilization release (%d%%)", inv.Reference, inv.MobilizationPercentage)).
			Save(ctx)
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to record mobilization transaction")
		}

		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      walletType,
			CreditAmount:    mobilizationAmount,
			Transaction:     mobTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to credit mobilization amount")
		}
	}

	// 3. Credit Invoicer Holding Amount (HoldingBalance)
	if holdingAmount > 0 {
		holdTx, err := tx.Transaction.Create().
			SetReference(fmt.Sprintf("TXN-HLD-%s", util.GenerateRandomString(8))).
			SetType(transaction.TypePAYMENT).
			SetChannel(transaction.ChannelINTERNAL).
			SetStatus(transaction.StatusSUCCESS).
			SetCurrency(inv.Currency).
			SetAmount(holdingAmount).
			SetSummary(fmt.Sprintf("Invoice %s held balance in wallet", inv.Reference)).
			Save(ctx)
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to record holding transaction")
		}

		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      walletType,
			CreditAmount:    holdingAmount,
			Transaction:     holdTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.HoldingBalance,
		})
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to credit holding balance")
		}
	}

	// 4. Update Invoice Status
	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		u.SetStatus(entinvoice.StatusPAID).
			SetPaymentStatus(entinvoice.PaymentStatusPAID).
			SetFulfillmentStatus(entinvoice.FulfillmentStatusIN_PROGRESS).
			SetPaidAmount(inv.Amount).
			SetMobilizationAmount(mobilizationAmount).
			SetHoldingAmount(holdingAmount).
			SetRecipientOwnerID(payload.PayerOwnerID).
			SetPaidAt(now)
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to update invoice after payment")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit invoice payment transaction")
	}

	// Start Temporal fulfillment workflow if available
	if s.temporalClient != nil {
		workflowID := fmt.Sprintf("invoice-fulfillment-%s", inv.ID)
		workflowOpts := client.StartWorkflowOptions{
			ID:        workflowID,
			TaskQueue: "invoice-task-queue",
		}
		we, err := s.temporalClient.ExecuteWorkflow(context.Background(), workflowOpts, "InvoiceFulfillmentWorkflow", inv.ID)
		if err == nil {
			_, _ = s.repo.UpdateInvoice(context.Background(), inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
				return u.SetWorkflowID(we.GetID())
			})
		}
	}

	return FromEntInvoice(updated), nil
}

// Rule 1 & Rule 5: Both parties confirm fulfillment.
func (s *service) ConfirmInvoiceFulfillment(ctx context.Context, payload *ConfirmFulfillmentPayload) (*InvoiceResponse, error) {
	logger := log.LoggerInContext(ctx)

	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, payload.InvoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if inv.FulfillmentStatus != entinvoice.FulfillmentStatusIN_PROGRESS {
		return nil, errors.New(errors.ErrInvalidInput, "invoice fulfillment is not in progress")
	}

	now := time.Now()
	isInvoicer := payload.ConfirmerOwnerID == inv.InvoicerOwnerID
	isCustomer := payload.ConfirmerOwnerID == getRecipientOwnerID(inv)

	if !isInvoicer && !isCustomer {
		return nil, errors.New(errors.ErrUnauthorized, "only invoicer or client can confirm invoice fulfillment")
	}

	invoicerConfirmed := inv.InvoicerConfirmed
	customerConfirmed := inv.CustomerConfirmed
	var gracePeriodExpiresAt *time.Time

	if isInvoicer {
		invoicerConfirmed = true
		// Rule 5: If business marks completed but customer hasn't yet, start 5 days grace period
		if !customerConfirmed {
			expiry := now.Add(5 * 24 * time.Hour)
			gracePeriodExpiresAt = &expiry
		}
	}

	if isCustomer {
		customerConfirmed = true
	}

	// Both parties confirmed! Release remaining holding balance into available balance.
	bothConfirmed := invoicerConfirmed && customerConfirmed

	if bothConfirmed && inv.HoldingAmount > 0 {
		releaseTx, err := tx.Transaction.Create().
			SetReference(fmt.Sprintf("TXN-SETTLE-%s", util.GenerateRandomString(8))).
			SetType(transaction.TypePAYMENT).
			SetChannel(transaction.ChannelINTERNAL).
			SetStatus(transaction.StatusSUCCESS).
			SetCurrency(inv.Currency).
			SetAmount(inv.HoldingAmount).
			SetSummary(fmt.Sprintf("Invoice %s final completion settlement into available balance", inv.Reference)).
			Save(ctx)
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to record settlement transaction")
		}

		// Debit HoldingBalance
		err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      "DEFAULT",
			DebitAmount:     inv.HoldingAmount,
			Transaction:     releaseTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.HoldingBalance,
		})
		if err != nil {
			logger.WithError(err).Error("failed to debit holding balance during fulfillment")
			return nil, errors.New(errors.ErrFailed, "failed to release holding balance")
		}

		// Credit AvailableBalance
		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      "DEFAULT",
			CreditAmount:    inv.HoldingAmount,
			Transaction:     releaseTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			logger.WithError(err).Error("failed to credit available balance during fulfillment")
			return nil, errors.New(errors.ErrFailed, "failed to credit available balance")
		}
	}

	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		if isInvoicer {
			u.SetInvoicerConfirmed(true).SetInvoicerConfirmedAt(now)
			if gracePeriodExpiresAt != nil {
				u.SetGracePeriodExpiresAt(*gracePeriodExpiresAt)
			}
		}
		if isCustomer {
			u.SetCustomerConfirmed(true).SetCustomerConfirmedAt(now)
		}

		if bothConfirmed {
			u.SetFulfillmentStatus(entinvoice.FulfillmentStatusCOMPLETED).
				SetSettledAmount(inv.Amount).
				SetHoldingAmount(0).
				SetCompletedAt(now)
		}
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to update invoice fulfillment")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit confirmation transaction")
	}

	return FromEntInvoice(updated), nil
}

// Rule 2: If Invoice is cancelled by the business the full amount is expected to be refunded.
func (s *service) CancelInvoiceByBusiness(ctx context.Context, payload *CancelByBusinessPayload) (*InvoiceResponse, error) {
	logger := log.LoggerInContext(ctx)

	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, payload.InvoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if inv.InvoicerOwnerID != payload.InvoicerOwnerID {
		return nil, errors.New(errors.ErrUnauthorized, "only the invoicer can cancel the invoice under this rule")
	}

	if inv.FulfillmentStatus == entinvoice.FulfillmentStatusCOMPLETED || inv.FulfillmentStatus == entinvoice.FulfillmentStatusCANCELLED {
		return nil, errors.New(errors.ErrInvalidInput, "cannot cancel an already completed or cancelled invoice")
	}

	now := time.Now()

	// If invoice was paid, refund 100% of the funds to the customer
	if inv.PaymentStatus == entinvoice.PaymentStatusPAID && inv.PaidAmount > 0 {
		refundTx, err := tx.Transaction.Create().
			SetReference(fmt.Sprintf("TXN-REF-%s", util.GenerateRandomString(8))).
			SetType(transaction.TypeREFUND).
			SetChannel(transaction.ChannelINTERNAL).
			SetStatus(transaction.StatusSUCCESS).
			SetCurrency(inv.Currency).
			SetAmount(inv.PaidAmount).
			SetSummary(fmt.Sprintf("Full refund for invoice %s cancelled by business: %s", inv.Reference, payload.Reason)).
			Save(ctx)
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to record refund transaction")
		}

		// Debit Invoicer's released mobilization amount from available balance
		if inv.MobilizationAmount > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     inv.MobilizationAmount,
				Transaction:     refundTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.AvailableBalance,
			})
			if err != nil {
				logger.WithError(err).Error("failed to debit mobilization amount from invoicer during cancellation")
				return nil, errors.New(errors.ErrFailed, "failed to reverse invoicer mobilization funds")
			}
		}

		// Debit Invoicer's holding balance
		if inv.HoldingAmount > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     inv.HoldingAmount,
				Transaction:     refundTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.HoldingBalance,
			})
			if err != nil {
				logger.WithError(err).Error("failed to debit holding balance during cancellation")
				return nil, errors.New(errors.ErrFailed, "failed to reverse invoicer holding funds")
			}
		}

		// Credit Customer's available balance with the full amount
		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         getRecipientOwnerID(inv),
			WalletType:      "DEFAULT",
			CreditAmount:    inv.PaidAmount,
			Transaction:     refundTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			logger.WithError(err).Error("failed to credit customer full refund")
			return nil, errors.New(errors.ErrFailed, "failed to credit refund to customer")
		}
	}

	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		u.SetStatus(entinvoice.StatusCANCELLED).
			SetFulfillmentStatus(entinvoice.FulfillmentStatusCANCELLED).
			SetCancelledAt(now).
			SetHoldingAmount(0)
		if inv.PaymentStatus == entinvoice.PaymentStatusPAID {
			u.SetPaymentStatus(entinvoice.PaymentStatusREFUNDED).
				SetRefundedAmount(inv.PaidAmount)
		}
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to update invoice on cancellation")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit cancellation")
	}

	return FromEntInvoice(updated), nil
}

// Rule 3: If partial completion is done (out of 5 items 3 were done), the undone cost is refunded.
func (s *service) SettlePartialCompletion(ctx context.Context, payload *PartialCompletionPayload) (*InvoiceResponse, error) {
	logger := log.LoggerInContext(ctx)

	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, payload.InvoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if inv.InvoicerOwnerID != payload.CallerOwnerID && getRecipientOwnerID(inv) != payload.CallerOwnerID {
		return nil, errors.New(errors.ErrUnauthorized, "unauthorized to settle partial completion")
	}

	if inv.FulfillmentStatus != entinvoice.FulfillmentStatusIN_PROGRESS && inv.FulfillmentStatus != entinvoice.FulfillmentStatusDISPUTED {
		return nil, errors.New(errors.ErrInvalidInput, "invoice is not in progress or disputed")
	}

	completedSet := make(map[string]bool)
	for _, id := range payload.CompletedItemIDs {
		completedSet[id] = true
	}

	var doneCost int64
	var undoneCost int64
	updatedItems := make([]schema.InvoiceItem, len(inv.Items))

	for i, it := range inv.Items {
		itemCopy := it
		if completedSet[it.ID] {
			itemCopy.Status = ItemStatusCompleted
			doneCost += it.TotalAmount
		} else {
			itemCopy.Status = ItemStatusUndone
			undoneCost += it.TotalAmount
		}
		updatedItems[i] = itemCopy
	}

	// Financial adjustment:
	// Invoicer should end up with doneCost in AvailableBalance.
	// Customer should receive undoneCost refunded into AvailableBalance.
	// Currently, invoicer has inv.MobilizationAmount in AvailableBalance and inv.HoldingAmount in HoldingBalance.
	now := time.Now()

	adjTx, err := tx.Transaction.Create().
		SetReference(fmt.Sprintf("TXN-PARTIAL-%s", util.GenerateRandomString(8))).
		SetType(transaction.TypeADJUSTMENT).
		SetChannel(transaction.ChannelINTERNAL).
		SetStatus(transaction.StatusSUCCESS).
		SetCurrency(inv.Currency).
		SetAmount(inv.Amount).
		SetSummary(fmt.Sprintf("Partial completion settlement for invoice %s: %d completed, %d undone", inv.Reference, doneCost, undoneCost)).
		Save(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to record adjustment transaction")
	}

	if doneCost >= inv.MobilizationAmount {
		// Invoicer needs additional release from holding balance
		additionalRelease := doneCost - inv.MobilizationAmount
		if additionalRelease > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     additionalRelease,
				Transaction:     adjTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.HoldingBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to debit holding balance for partial completion")
			}

			err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				CreditAmount:    additionalRelease,
				Transaction:     adjTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.AvailableBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to credit available balance for partial completion")
			}
		}

		// Remaining holding balance goes to customer as refund
		if undoneCost > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     undoneCost,
				Transaction:     adjTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.HoldingBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to debit undone cost from holding balance")
			}

			err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
				OwnerID:         getRecipientOwnerID(inv),
				WalletType:      "DEFAULT",
				CreditAmount:    undoneCost,
				Transaction:     adjTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.AvailableBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to credit undone refund to customer")
			}
		}
	} else {
		// Invoicer mobilization was more than done cost; claw back difference
		clawback := inv.MobilizationAmount - doneCost
		err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      "DEFAULT",
			DebitAmount:     clawback,
			Transaction:     adjTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			logger.WithError(err).Error("failed to clawback excess mobilization funds")
			return nil, errors.New(errors.ErrFailed, "failed to clawback excess mobilization funds")
		}

		if inv.HoldingAmount > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     inv.HoldingAmount,
				Transaction:     adjTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.HoldingBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to debit holding balance during clawback")
			}
		}

		// Refund full undoneCost to customer
		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         getRecipientOwnerID(inv),
			WalletType:      "DEFAULT",
			CreditAmount:    undoneCost,
			Transaction:     adjTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to credit undone refund to customer")
		}
	}

	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		u.SetItems(updatedItems).
			SetFulfillmentStatus(entinvoice.FulfillmentStatusCOMPLETED).
			SetPaymentStatus(entinvoice.PaymentStatusPARTIALLY_REFUNDED).
			SetSettledAmount(doneCost).
			SetRefundedAmount(undoneCost).
			SetHoldingAmount(0).
			SetCompletedAt(now)
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to update invoice after partial completion")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit partial completion")
	}

	return FromEntInvoice(updated), nil
}

// Rule 4: If the customer cancels the invoice after payment, there will be a penalty for cancellation.
// Cancellation fee is configurable. Amount minus cancellation fee is refunded.
func (s *service) CancelInvoiceByCustomer(ctx context.Context, payload *CancelByCustomerPayload) (*InvoiceResponse, error) {
	logger := log.LoggerInContext(ctx)

	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, payload.InvoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if getRecipientOwnerID(inv) != payload.CustomerOwnerID {
		return nil, errors.New(errors.ErrUnauthorized, "only the recipient/customer can cancel under this rule")
	}

	if inv.FulfillmentStatus == entinvoice.FulfillmentStatusCOMPLETED || inv.FulfillmentStatus == entinvoice.FulfillmentStatusCANCELLED {
		return nil, errors.New(errors.ErrInvalidInput, "cannot cancel an already completed or cancelled invoice")
	}

	now := time.Now()

	// If invoice was paid:
	if inv.PaymentStatus == entinvoice.PaymentStatusPAID && inv.PaidAmount > 0 {
		// Calculate configurable cancellation penalty fee
		penaltyFee := (inv.PaidAmount * int64(inv.CancellationFeePercentage)) / 100
		refundAmount := inv.PaidAmount - penaltyFee

		cancelTx, err := tx.Transaction.Create().
			SetReference(fmt.Sprintf("TXN-CAN-%s", util.GenerateRandomString(8))).
			SetType(transaction.TypeREFUND).
			SetChannel(transaction.ChannelINTERNAL).
			SetStatus(transaction.StatusSUCCESS).
			SetCurrency(inv.Currency).
			SetAmount(refundAmount).
			SetSummary(fmt.Sprintf("Customer cancellation refund for invoice %s minus %d%% fee", inv.Reference, inv.CancellationFeePercentage)).
			Save(ctx)
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to record cancellation refund transaction")
		}

		// Adjust invoicer's balances so invoicer nets exactly penaltyFee:
		if inv.MobilizationAmount >= penaltyFee {
			// Claw back excess mobilization from invoicer available balance
			excessMobilization := inv.MobilizationAmount - penaltyFee
			if excessMobilization > 0 {
				err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
					OwnerID:         inv.InvoicerOwnerID,
					WalletType:      "DEFAULT",
					DebitAmount:     excessMobilization,
					Transaction:     cancelTx,
					DBTransaction:   tx,
					AffectedBalance: wallet.AvailableBalance,
				})
				if err != nil {
					logger.WithError(err).Error("failed to debit excess mobilization from invoicer")
					return nil, errors.New(errors.ErrFailed, "failed to debit excess mobilization")
				}
			}

			// Clear invoicer's holding balance
			if inv.HoldingAmount > 0 {
				err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
					OwnerID:         inv.InvoicerOwnerID,
					WalletType:      "DEFAULT",
					DebitAmount:     inv.HoldingAmount,
					Transaction:     cancelTx,
					DBTransaction:   tx,
					AffectedBalance: wallet.HoldingBalance,
				})
				if err != nil {
					return nil, errors.New(errors.ErrFailed, "failed to debit holding balance during customer cancellation")
				}
			}
		} else {
			// Mobilization was less than penalty fee; release difference from holding to invoicer available balance
			additionalPenalty := penaltyFee - inv.MobilizationAmount
			if additionalPenalty > 0 {
				err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
					OwnerID:         inv.InvoicerOwnerID,
					WalletType:      "DEFAULT",
					DebitAmount:     additionalPenalty,
					Transaction:     cancelTx,
					DBTransaction:   tx,
					AffectedBalance: wallet.HoldingBalance,
				})
				if err != nil {
					return nil, errors.New(errors.ErrFailed, "failed to debit holding balance for cancellation penalty")
				}

				err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
					OwnerID:         inv.InvoicerOwnerID,
					WalletType:      "DEFAULT",
					CreditAmount:    additionalPenalty,
					Transaction:     cancelTx,
					DBTransaction:   tx,
					AffectedBalance: wallet.AvailableBalance,
				})
				if err != nil {
					return nil, errors.New(errors.ErrFailed, "failed to credit cancellation penalty to invoicer available balance")
				}
			}

			// Remaining holding balance
			remainingHolding := inv.HoldingAmount - additionalPenalty
			if remainingHolding > 0 {
				err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
					OwnerID:         inv.InvoicerOwnerID,
					WalletType:      "DEFAULT",
					DebitAmount:     remainingHolding,
					Transaction:     cancelTx,
					DBTransaction:   tx,
					AffectedBalance: wallet.HoldingBalance,
				})
				if err != nil {
					return nil, errors.New(errors.ErrFailed, "failed to debit remaining holding balance")
				}
			}
		}

		// Credit Customer with Refund (PaidAmount - PenaltyFee)
		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         getRecipientOwnerID(inv),
			WalletType:      "DEFAULT",
			CreditAmount:    refundAmount,
			Transaction:     cancelTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			logger.WithError(err).Error("failed to credit refund to customer after cancellation penalty")
			return nil, errors.New(errors.ErrFailed, "failed to credit refund to customer")
		}

		updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
			u.SetStatus(entinvoice.StatusCANCELLED).
				SetPaymentStatus(entinvoice.PaymentStatusPARTIALLY_REFUNDED).
				SetFulfillmentStatus(entinvoice.FulfillmentStatusCANCELLED).
				SetCancellationFeeAmount(penaltyFee).
				SetRefundedAmount(refundAmount).
				SetSettledAmount(penaltyFee).
				SetHoldingAmount(0).
				SetCancelledAt(now)
			return u
		})
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to update invoice on customer cancellation")
		}

		if err := tx.Commit(); err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to commit customer cancellation")
		}

		return FromEntInvoice(updated), nil
	}

	// If unpaid:
	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		u.SetStatus(entinvoice.StatusCANCELLED).
			SetPaymentStatus(entinvoice.PaymentStatusCANCELLED).
			SetFulfillmentStatus(entinvoice.FulfillmentStatusCANCELLED).
			SetCancelledAt(now)
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to cancel unpaid invoice")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit cancellation")
	}

	return FromEntInvoice(updated), nil
}

// Rule 6: If customer raises a concern then there will be an intermediary process that will run for 21 days.
func (s *service) RaiseConcern(ctx context.Context, payload *RaiseConcernPayload) (*InvoiceResponse, error) {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, payload.InvoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if getRecipientOwnerID(inv) != payload.CustomerOwnerID {
		return nil, errors.New(errors.ErrUnauthorized, "only customer can raise concern for this invoice")
	}

	if inv.FulfillmentStatus != entinvoice.FulfillmentStatusIN_PROGRESS {
		return nil, errors.New(errors.ErrInvalidInput, "can only dispute an in-progress invoice")
	}

	now := time.Now()
	disputeExpiry := now.Add(21 * 24 * time.Hour)

	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		u.SetFulfillmentStatus(entinvoice.FulfillmentStatusDISPUTED).
			SetCustomerDisputed(true).
			SetCustomerDisputeReason(payload.Reason).
			SetCustomerDisputedAt(now).
			SetDisputePeriodExpiresAt(disputeExpiry)
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to register dispute")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit dispute")
	}

	return FromEntInvoice(updated), nil
}

// Rule 6: If resolution is not reached within 21 days, an admin will manually decide how it gets resolved.
func (s *service) ResolveDisputeByAdmin(ctx context.Context, payload *AdminResolvePayload) (*InvoiceResponse, error) {
	logger := log.LoggerInContext(ctx)

	if payload.RefundToCustomerAmount < 0 || payload.ReleaseToInvoicerAmount < 0 {
		return nil, errors.New(errors.ErrInvalidInput, "amounts cannot be negative")
	}

	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, payload.InvoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if inv.FulfillmentStatus != entinvoice.FulfillmentStatusDISPUTED {
		return nil, errors.New(errors.ErrInvalidInput, "can only admin-resolve a disputed invoice")
	}

	totalDecided := payload.RefundToCustomerAmount + payload.ReleaseToInvoicerAmount
	if totalDecided != inv.PaidAmount {
		return nil, errors.New(errors.ErrInvalidInput, fmt.Sprintf("sum of refund (%d) and release (%d) must equal total paid amount (%d)",
			payload.RefundToCustomerAmount, payload.ReleaseToInvoicerAmount, inv.PaidAmount))
	}

	now := time.Now()
	adminTx, err := tx.Transaction.Create().
		SetReference(fmt.Sprintf("TXN-ADM-%s", util.GenerateRandomString(8))).
		SetType(transaction.TypeADJUSTMENT).
		SetChannel(transaction.ChannelINTERNAL).
		SetStatus(transaction.StatusSUCCESS).
		SetCurrency(inv.Currency).
		SetAmount(inv.PaidAmount).
		SetSummary(fmt.Sprintf("Admin dispute resolution by %s for invoice %s: %s", payload.AdminUserID, inv.Reference, payload.ResolutionNotes)).
		Save(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to record admin resolution transaction")
	}

	targetInvoicerAmount := payload.ReleaseToInvoicerAmount
	targetCustomerRefund := payload.RefundToCustomerAmount

	// Currently invoicer has inv.MobilizationAmount in available balance and inv.HoldingAmount in holding balance
	if targetInvoicerAmount >= inv.MobilizationAmount {
		additionalRelease := targetInvoicerAmount - inv.MobilizationAmount
		if additionalRelease > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     additionalRelease,
				Transaction:     adminTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.HoldingBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to debit holding balance for admin resolution")
			}

			err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				CreditAmount:    additionalRelease,
				Transaction:     adminTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.AvailableBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to credit available balance for admin resolution")
			}
		}

		// Refund remainder to customer
		if targetCustomerRefund > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     targetCustomerRefund,
				Transaction:     adminTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.HoldingBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to debit customer refund from holding balance")
			}

			err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
				OwnerID:         getRecipientOwnerID(inv),
				WalletType:      "DEFAULT",
				CreditAmount:    targetCustomerRefund,
				Transaction:     adminTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.AvailableBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to credit refund to customer")
			}
		}
	} else {
		// Invoicer needs to return portion of mobilization
		clawback := inv.MobilizationAmount - targetInvoicerAmount
		err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      "DEFAULT",
			DebitAmount:     clawback,
			Transaction:     adminTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			logger.WithError(err).Error("failed to clawback mobilization for admin resolution")
			return nil, errors.New(errors.ErrFailed, "failed to clawback invoicer funds")
		}

		if inv.HoldingAmount > 0 {
			err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
				OwnerID:         inv.InvoicerOwnerID,
				WalletType:      "DEFAULT",
				DebitAmount:     inv.HoldingAmount,
				Transaction:     adminTx,
				DBTransaction:   tx,
				AffectedBalance: wallet.HoldingBalance,
			})
			if err != nil {
				return nil, errors.New(errors.ErrFailed, "failed to clear holding balance")
			}
		}

		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         getRecipientOwnerID(inv),
			WalletType:      "DEFAULT",
			CreditAmount:    targetCustomerRefund,
			Transaction:     adminTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to credit customer refund")
		}
	}

	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		u.SetFulfillmentStatus(entinvoice.FulfillmentStatusRESOLVED).
			SetAdminResolution(fmt.Sprintf("%s (Admin: %s)", payload.ResolutionNotes, payload.AdminUserID)).
			SetSettledAmount(targetInvoicerAmount).
			SetRefundedAmount(targetCustomerRefund).
			SetHoldingAmount(0).
			SetCompletedAt(now)
		if targetCustomerRefund > 0 {
			u.SetPaymentStatus(entinvoice.PaymentStatusPARTIALLY_REFUNDED)
		}
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to update invoice on admin resolution")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit admin resolution")
	}

	return FromEntInvoice(updated), nil
}

// Rule 5: 5-Day Grace Period Expiration Auto-Completion
func (s *service) ProcessGracePeriodExpiration(ctx context.Context, invoiceID string) (*InvoiceResponse, error) {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "request failed")
	}
	defer tx.Rollback()

	inv, err := s.repo.GetInvoiceByIDWithLock(ctx, tx, invoiceID)
	if err != nil || inv == nil {
		return nil, errors.New(errors.ErrNotFound, "invoice not found")
	}

	if inv.FulfillmentStatus != entinvoice.FulfillmentStatusIN_PROGRESS {
		return nil, errors.New(errors.ErrInvalidInput, "invoice is not in progress")
	}
	if !inv.InvoicerConfirmed {
		return nil, errors.New(errors.ErrInvalidInput, "invoicer has not marked invoice as completed")
	}
	if inv.CustomerDisputed {
		return nil, errors.New(errors.ErrInvalidInput, "invoice is disputed and cannot auto-complete")
	}
	if inv.GracePeriodExpiresAt == nil || time.Now().Before(*inv.GracePeriodExpiresAt) {
		return nil, errors.New(errors.ErrInvalidInput, "grace period has not expired yet")
	}

	now := time.Now()

	// Release holding balance into invoicer available balance
	if inv.HoldingAmount > 0 {
		autoTx, err := tx.Transaction.Create().
			SetReference(fmt.Sprintf("TXN-AUTO-%s", util.GenerateRandomString(8))).
			SetType(transaction.TypePAYMENT).
			SetChannel(transaction.ChannelINTERNAL).
			SetStatus(transaction.StatusSUCCESS).
			SetCurrency(inv.Currency).
			SetAmount(inv.HoldingAmount).
			SetSummary(fmt.Sprintf("Auto-completion release after 5-day grace period for invoice %s", inv.Reference)).
			Save(ctx)
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to record auto-settlement transaction")
		}

		err = s.walletService.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      "DEFAULT",
			DebitAmount:     inv.HoldingAmount,
			Transaction:     autoTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.HoldingBalance,
		})
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to debit holding balance during auto-completion")
		}

		err = s.walletService.CreditWallet(ctx, &wallet.CreditWalletPayload{
			OwnerID:         inv.InvoicerOwnerID,
			WalletType:      "DEFAULT",
			CreditAmount:    inv.HoldingAmount,
			Transaction:     autoTx,
			DBTransaction:   tx,
			AffectedBalance: wallet.AvailableBalance,
		})
		if err != nil {
			return nil, errors.New(errors.ErrFailed, "failed to credit available balance during auto-completion")
		}
	}

	updated, err := s.repo.UpdateInvoiceWithTx(ctx, tx, inv.ID, func(u *ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne {
		u.SetFulfillmentStatus(entinvoice.FulfillmentStatusCOMPLETED).
			SetSettledAmount(inv.Amount).
			SetHoldingAmount(0).
			SetCompletedAt(now)
		return u
	})
	if err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to update invoice on auto-completion")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.New(errors.ErrFailed, "failed to commit auto-completion")
	}

	return FromEntInvoice(updated), nil
}

func (s *service) buildPDFData(inv *ent.Invoice) *pdf.InvoicePDFData {
	pdfItems := make([]pdf.InvoicePDFItem, 0, len(inv.Items))
	for i, it := range inv.Items {
		pdfItems = append(pdfItems, pdf.InvoicePDFItem{
			Index:       i + 1,
			Description: it.Description,
			Quantity:    it.Quantity,
			UnitPrice:   fmt.Sprintf("%.2f", float64(it.UnitPrice)/100.0),
			TotalAmount: fmt.Sprintf("%.2f", float64(it.TotalAmount)/100.0),
			Status:      it.Status,
		})
	}

	return &pdf.InvoicePDFData{
		InvoiceReference:          inv.Reference,
		Title:                     inv.Title,
		Description:               inv.Description,
		Currency:                  inv.Currency,
		TotalAmount:               fmt.Sprintf("%.2f", float64(inv.Amount)/100.0),
		PaidAmount:                fmt.Sprintf("%.2f", float64(inv.PaidAmount)/100.0),
		MobilizationPercentage:    inv.MobilizationPercentage,
		MobilizationAmount:        fmt.Sprintf("%.2f", float64(inv.MobilizationAmount)/100.0),
		HoldingAmount:             fmt.Sprintf("%.2f", float64(inv.HoldingAmount)/100.0),
		CancellationFeePercentage: inv.CancellationFeePercentage,
		PaymentStatus:             string(inv.PaymentStatus),
		FulfillmentStatus:         string(inv.FulfillmentStatus),
		InvoicerName:              inv.InvoicerOwnerID,
		InvoicerEmail:             inv.RecipientEmail,
		RecipientName:             inv.RecipientName,
		RecipientEmail:            inv.RecipientEmail,
		IssuedAt:                  inv.CreatedAt,
		DueAt:                     inv.DueAt,
		Terms:                     inv.Terms,
		Items:                     pdfItems,
	}
}
