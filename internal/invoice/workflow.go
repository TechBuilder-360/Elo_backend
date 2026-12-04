package invoice

import (
	"context"
	"fmt"
	"time"

	"github.com/Toflex/directory_v2/internal/email"
	"github.com/Toflex/directory_v2/pkg/log"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	InvoiceTaskQueue = "invoice-task-queue"

	SignalBusinessConfirm = "BusinessConfirmSignal"
	SignalCustomerConfirm = "CustomerConfirmSignal"
	SignalRaiseConcern    = "ConcernSignal"
	SignalCancel          = "CancelSignal"
	SignalResolved        = "ResolvedSignal"
)

type InvoiceActivities struct {
	service IService
}

func NewInvoiceActivities(svc IService) *InvoiceActivities {
	return &InvoiceActivities{service: svc}
}

func (a *InvoiceActivities) SendCustomerReminderActivity(ctx context.Context, invoiceID string) error {
	logger := log.LoggerInContext(ctx).WithField("invoice_id", invoiceID)
	logger.Info("Sending 5-day fulfillment confirmation reminder to customer")

	inv, err := a.service.GetInvoice(ctx, invoiceID, "")
	if err != nil {
		return err
	}

	return email.NewInvoiceEmailTask(email.InvoiceEmailPayload{
		ToMail:              inv.RecipientEmail,
		ToName:              inv.RecipientName,
		InvoicerName:        inv.InvoicerOwnerID,
		InvoiceReference:    inv.Reference,
		Currency:            inv.Currency,
		TotalAmount:         fmt.Sprintf("%.2f", float64(inv.Amount)/100.0),
		MobilizationPercent: inv.MobilizationPercentage,
	})
}

func (a *InvoiceActivities) AutoCompleteInvoiceActivity(ctx context.Context, invoiceID string) error {
	logger := log.LoggerInContext(ctx).WithField("invoice_id", invoiceID)
	logger.Info("Executing auto-completion after 5-day grace period expiration")

	_, err := a.service.ProcessGracePeriodExpiration(ctx, invoiceID)
	return err
}

func (a *InvoiceActivities) NotifyAdminDisputeExpiredActivity(ctx context.Context, invoiceID string) error {
	logger := log.LoggerInContext(ctx).WithField("invoice_id", invoiceID)
	logger.Warning("21-day dispute mediation period expired without resolution; notifying admin")
	return nil
}

// InvoiceFulfillmentWorkflow coordinates Rules 1, 5, and 6.
func InvoiceFulfillmentWorkflow(ctx workflow.Context, invoiceID string) error {
	logger := workflow.GetLogger(ctx)
	logger.Info("Starting InvoiceFulfillmentWorkflow", "invoice_id", invoiceID)

	ao := workflow.ActivityOptions{
		StartToCloseTimeout: 1 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    3,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	bizChan := workflow.GetSignalChannel(ctx, SignalBusinessConfirm)
	custChan := workflow.GetSignalChannel(ctx, SignalCustomerConfirm)
	concernChan := workflow.GetSignalChannel(ctx, SignalRaiseConcern)
	cancelChan := workflow.GetSignalChannel(ctx, SignalCancel)
	resolveChan := workflow.GetSignalChannel(ctx, SignalResolved)

	var businessConfirmed bool
	var customerConfirmed bool
	var disputed bool
	var completed bool
	var cancelled bool

	for !completed && !cancelled {
		// If business confirmed and customer has not, enter 5-day grace period (Rule 5)
		if businessConfirmed && !customerConfirmed && !disputed {
			_ = workflow.ExecuteActivity(ctx, "SendCustomerReminderActivity", invoiceID).Get(ctx, nil)

			timerFuture := workflow.NewTimer(ctx, 5*24*time.Hour)
			selector := workflow.NewSelector(ctx)

			var timerFired bool
			selector.AddFuture(timerFuture, func(f workflow.Future) {
				timerFired = true
			})
			selector.AddReceive(custChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				customerConfirmed = true
			})
			selector.AddReceive(concernChan, func(c workflow.ReceiveChannel, more bool) {
				var reason string
				c.Receive(ctx, &reason)
				disputed = true
			})
			selector.AddReceive(cancelChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				cancelled = true
			})

			selector.Select(ctx)

			if timerFired && !customerConfirmed && !disputed && !cancelled {
				// 5 days grace period expired without feedback -> auto complete (Rule 5)
				_ = workflow.ExecuteActivity(ctx, "AutoCompleteInvoiceActivity", invoiceID).Get(ctx, nil)
				completed = true
				break
			}
		}

		// If disputed, enter 21-day mediation process (Rule 6)
		if disputed {
			disputeTimer := workflow.NewTimer(ctx, 21*24*time.Hour)
			dSelector := workflow.NewSelector(ctx)

			var disputeExpired bool
			dSelector.AddFuture(disputeTimer, func(f workflow.Future) {
				disputeExpired = true
			})
			dSelector.AddReceive(resolveChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				completed = true
			})
			dSelector.AddReceive(cancelChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				cancelled = true
			})

			dSelector.Select(ctx)

			if disputeExpired && !completed && !cancelled {
				// 21 days expired -> notify admin for manual decision (Rule 6)
				_ = workflow.ExecuteActivity(ctx, "NotifyAdminDisputeExpiredActivity", invoiceID).Get(ctx, nil)
				// Wait for admin resolution signal
				resolveChan.Receive(ctx, nil)
				completed = true
				break
			}
		}

		if businessConfirmed && customerConfirmed {
			completed = true
			break
		}

		// General wait for incoming signals
		if !businessConfirmed && !customerConfirmed && !disputed && !cancelled {
			genSelector := workflow.NewSelector(ctx)
			genSelector.AddReceive(bizChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				businessConfirmed = true
			})
			genSelector.AddReceive(custChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				customerConfirmed = true
			})
			genSelector.AddReceive(concernChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				disputed = true
			})
			genSelector.AddReceive(cancelChan, func(c workflow.ReceiveChannel, more bool) {
				c.Receive(ctx, nil)
				cancelled = true
			})
			genSelector.Select(ctx)
		}
	}

	logger.Info("InvoiceFulfillmentWorkflow ended", "invoice_id", invoiceID, "completed", completed, "cancelled", cancelled)
	return nil
}
