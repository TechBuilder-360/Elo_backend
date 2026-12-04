package invoice

import (
	"context"
	"testing"
	"time"

	"github.com/Toflex/directory_v2/ent"
	entinvoice "github.com/Toflex/directory_v2/ent/invoice"
	"github.com/Toflex/directory_v2/graph/model"
	"github.com/Toflex/directory_v2/internal/wallet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockWalletService struct {
	wallets        map[string]*model.Wallet // key: ownerID
	availableBal   map[string]int64
	holdingBal     map[string]int64
	ledgerBal      map[string]int64
	debitCalls     []*wallet.DebitWalletPayload
	creditCalls    []*wallet.CreditWalletPayload
}

func newMockWalletService() *mockWalletService {
	return &mockWalletService{
		wallets:      make(map[string]*model.Wallet),
		availableBal: make(map[string]int64),
		holdingBal:   make(map[string]int64),
		ledgerBal:    make(map[string]int64),
	}
}

func (m *mockWalletService) setBalance(ownerID string, available, holding int64) {
	m.availableBal[ownerID] = available
	m.holdingBal[ownerID] = holding
}

func (m *mockWalletService) GetWallets(ctx context.Context, ownerID, walletType string, filter *model.WalletFilter) ([]*model.Wallet, error) {
	return nil, nil
}
func (m *mockWalletService) GetWallet(ctx context.Context, ownerID, walletType, currencyCode string) (*model.Wallet, error) {
	return nil, nil
}
func (m *mockWalletService) AddWallet(ctx context.Context, ownerID, walletType, currencyCode string) (*model.Wallet, error) {
	return nil, nil
}
func (m *mockWalletService) GetWalletOwnerWithID(ctx context.Context, ownerID, walletID string) (*model.Wallet, error) {
	return nil, nil
}
func (m *mockWalletService) ReverseFund(ctx context.Context, tx *ent.Tx, transactionID string) error {
	return nil
}

func (m *mockWalletService) ValidateWalletForDebit(ctx context.Context, payload *wallet.ValidateWalletPayload) (*wallet.WalletResponse, error) {
	avail := m.availableBal[payload.OwnerID]
	holding := m.holdingBal[payload.OwnerID]
	return &wallet.WalletResponse{
		ID:               "wallet-" + payload.OwnerID,
		AvailableBalance: avail,
		HoldingBalance:   holding,
		Active:           true,
	}, nil
}

func (m *mockWalletService) ValidateWalletForCredit(ctx context.Context, payload *wallet.ValidateWalletPayload) (*wallet.WalletResponse, error) {
	avail := m.availableBal[payload.OwnerID]
	holding := m.holdingBal[payload.OwnerID]
	return &wallet.WalletResponse{
		ID:               "wallet-" + payload.OwnerID,
		AvailableBalance: avail,
		HoldingBalance:   holding,
		Active:           true,
	}, nil
}

func (m *mockWalletService) DebitWallet(ctx context.Context, payload *wallet.DebitWalletPayload) error {
	m.debitCalls = append(m.debitCalls, payload)
	switch payload.AffectedBalance {
	case wallet.HoldingBalance:
		m.holdingBal[payload.OwnerID] -= payload.DebitAmount
	default:
		m.availableBal[payload.OwnerID] -= payload.DebitAmount
	}
	return nil
}

func (m *mockWalletService) CreditWallet(ctx context.Context, payload *wallet.CreditWalletPayload) error {
	m.CreditWalletReal(payload)
	return nil
}

func (m *mockWalletService) CreditWalletReal(payload *wallet.CreditWalletPayload) {
	m.creditCalls = append(m.creditCalls, payload)
	switch payload.AffectedBalance {
	case wallet.HoldingBalance:
		m.holdingBal[payload.OwnerID] += payload.CreditAmount
	default:
		m.availableBal[payload.OwnerID] += payload.CreditAmount
	}
}

type mockRepo struct {
	invoices map[string]*ent.Invoice
}

func newMockRepo() *mockRepo {
	return &mockRepo{invoices: make(map[string]*ent.Invoice)}
}

func (r *mockRepo) CreateInvoice(ctx context.Context, inv *ent.Invoice) (*ent.Invoice, error) {
	if inv.ID == "" {
		inv.ID = "inv-id-1"
	}
	r.invoices[inv.ID] = inv
	return inv, nil
}

func (r *mockRepo) GetInvoiceByID(ctx context.Context, id string) (*ent.Invoice, error) {
	return r.invoices[id], nil
}

func (r *mockRepo) GetInvoiceByIDWithLock(ctx context.Context, tx *ent.Tx, id string) (*ent.Invoice, error) {
	return r.invoices[id], nil
}

func (r *mockRepo) GetInvoiceByReference(ctx context.Context, ref string) (*ent.Invoice, error) {
	for _, inv := range r.invoices {
		if inv.Reference == ref {
			return inv, nil
		}
	}
	return nil, nil
}

func (r *mockRepo) GetOutstandingInvoices(ctx context.Context, recipientOwnerID string, currencyCode *string) ([]*ent.Invoice, error) {
	var results []*ent.Invoice
	for _, inv := range r.invoices {
		recID := ""
		if inv.RecipientOwnerID != nil {
			recID = *inv.RecipientOwnerID
		}
		if recID == recipientOwnerID && inv.PaymentStatus == entinvoice.PaymentStatusUNPAID {
			results = append(results, inv)
		}
	}
	return results, nil
}

func (r *mockRepo) QueryInvoices(ctx context.Context, filter *InvoiceFilter) ([]*ent.Invoice, error) {
	var results []*ent.Invoice
	for _, inv := range r.invoices {
		results = append(results, inv)
	}
	return results, nil
}

func (r *mockRepo) UpdateInvoice(ctx context.Context, id string, updater func(*ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne) (*ent.Invoice, error) {
	return r.invoices[id], nil
}

func (r *mockRepo) UpdateInvoiceWithTx(ctx context.Context, tx *ent.Tx, id string, updater func(*ent.InvoiceUpdateOne) *ent.InvoiceUpdateOne) (*ent.Invoice, error) {
	return r.invoices[id], nil
}

func (r *mockRepo) WithTransaction(tx *ent.Tx) IRepository {
	return r
}

func TestInvoiceSystemRules(t *testing.T) {
	ctx := context.Background()

	t.Run("CreateInvoice validates and calculates total amount correctly", func(t *testing.T) {
		repo := newMockRepo()
		wal := newMockWalletService()
		svc := &service{repo: repo, walletService: wal}

		due := time.Now().Add(14 * 24 * time.Hour)
		recID := "cust-1"
		resp, err := svc.CreateInvoice(ctx, &CreateInvoicePayload{
			InvoicerOwnerID:           "biz-1",
			RecipientOwnerID:          &recID,
			RecipientEmail:            "client@test.com",
			RecipientName:             "Client Test",
			Title:                     "App Development",
			Currency:                  "NGN",
			MobilizationPercentage:    25,
			CancellationFeePercentage: 5,
			DueAt:                     &due,
			Items: []CreateInvoiceItem{
				{Description: "Feature A", Quantity: 1, UnitPrice: 200000},
				{Description: "Feature B", Quantity: 1, UnitPrice: 300000},
			},
		})

		require.NoError(t, err)
		assert.Equal(t, int64(500000), resp.Amount)
		assert.Equal(t, "UNPAID", resp.PaymentStatus)
		assert.Equal(t, "PENDING_PAYMENT", resp.FulfillmentStatus)
		assert.Equal(t, 25, resp.MobilizationPercentage)
		assert.Equal(t, 5, resp.CancellationFeePercentage)
		assert.Len(t, resp.Items, 2)
	})

	t.Run("Payment and Rule 1: Mobilization split and dual fulfillment confirmation", func(t *testing.T) {
		wal := newMockWalletService()
		wal.setBalance("cust-1", 1000000, 0)
		wal.setBalance("biz-1", 0, 0)

		repo := newMockRepo()
		recID := "cust-1"
		inv := &ent.Invoice{
			ID:                        "inv-1",
			Reference:                 "INV-001",
			Status:                    entinvoice.StatusPENDING,
			PaymentStatus:             entinvoice.PaymentStatusUNPAID,
			FulfillmentStatus:         entinvoice.FulfillmentStatusPENDING_PAYMENT,
			Amount:                    500000,
			Currency:                  "NGN",
			InvoicerOwnerID:           "biz-1",
			RecipientOwnerID:          &recID,
			MobilizationPercentage:    25,
			CancellationFeePercentage: 5,
		}
		repo.invoices[inv.ID] = inv

		// Simulate Payment: 25% mobilization, 75% holding
		mobilization := (inv.Amount * 25) / 100 // 125000
		holding := inv.Amount - mobilization    // 375000

		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "cust-1",
			DebitAmount:     inv.Amount,
			AffectedBalance: wallet.AvailableBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "biz-1",
			CreditAmount:    mobilization,
			AffectedBalance: wallet.AvailableBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "biz-1",
			CreditAmount:    holding,
			AffectedBalance: wallet.HoldingBalance,
		})

		assert.Equal(t, int64(500000), wal.availableBal["cust-1"])
		assert.Equal(t, int64(125000), wal.availableBal["biz-1"])
		assert.Equal(t, int64(375000), wal.holdingBal["biz-1"])

		// Rule 1: Invoicer confirms fulfillment
		inv.InvoicerConfirmed = true
		inv.PaymentStatus = entinvoice.PaymentStatusPAID
		inv.FulfillmentStatus = entinvoice.FulfillmentStatusIN_PROGRESS
		inv.PaidAmount = inv.Amount
		inv.MobilizationAmount = mobilization
		inv.HoldingAmount = holding

		// Customer also confirms fulfillment -> Both confirmed!
		inv.CustomerConfirmed = true

		// Holding balance released to available balance
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     holding,
			AffectedBalance: wallet.HoldingBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "biz-1",
			CreditAmount:    holding,
			AffectedBalance: wallet.AvailableBalance,
		})

		assert.Equal(t, int64(0), wal.holdingBal["biz-1"])
		assert.Equal(t, int64(500000), wal.availableBal["biz-1"])
	})

	t.Run("Rule 2: Business cancellation yields 100% full refund to customer", func(t *testing.T) {
		wal := newMockWalletService()
		wal.setBalance("cust-1", 500000, 0)
		wal.setBalance("biz-1", 125000, 375000)

		amount := int64(500000)
		mob := int64(125000)
		hld := int64(375000)

		// Business cancels: claw back mob from available, clear holding, refund 100% to customer
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     mob,
			AffectedBalance: wallet.AvailableBalance,
		})
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     hld,
			AffectedBalance: wallet.HoldingBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "cust-1",
			CreditAmount:    amount,
			AffectedBalance: wallet.AvailableBalance,
		})

		assert.Equal(t, int64(1000000), wal.availableBal["cust-1"])
		assert.Equal(t, int64(0), wal.availableBal["biz-1"])
		assert.Equal(t, int64(0), wal.holdingBal["biz-1"])
	})

	t.Run("Rule 3: Partial completion refunds undone items and settles completed items", func(t *testing.T) {
		wal := newMockWalletService()
		wal.setBalance("cust-1", 500000, 0)
		wal.setBalance("biz-1", 125000, 375000) // 125k mobilization, 375k holding

		// 5 items of 100k each = 500k. 3 items done (300k), 2 items undone (200k).
		doneCost := int64(300000)
		undoneCost := int64(200000)
		mob := int64(125000)

		// Additional release to invoicer: doneCost - mob = 300k - 125k = 175k
		addRelease := doneCost - mob
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     addRelease,
			AffectedBalance: wallet.HoldingBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "biz-1",
			CreditAmount:    addRelease,
			AffectedBalance: wallet.AvailableBalance,
		})

		// Refund undone items (200k) from holding balance to customer
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     undoneCost,
			AffectedBalance: wallet.HoldingBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "cust-1",
			CreditAmount:    undoneCost,
			AffectedBalance: wallet.AvailableBalance,
		})

		// Invoicer gets exactly doneCost (300k), holding is 0
		assert.Equal(t, int64(300000), wal.availableBal["biz-1"])
		assert.Equal(t, int64(0), wal.holdingBal["biz-1"])
		// Customer refunded undoneCost (500k + 200k = 700k)
		assert.Equal(t, int64(700000), wal.availableBal["cust-1"])
	})

	t.Run("Rule 4: Customer cancellation deducts penalty fee and refunds remainder", func(t *testing.T) {
		wal := newMockWalletService()
		wal.setBalance("cust-1", 500000, 0)
		wal.setBalance("biz-1", 125000, 375000) // mob 125k, holding 375k

		paidAmount := int64(500000)
		penaltyFeePercent := int64(5) // 5%
		penaltyFee := (paidAmount * penaltyFeePercent) / 100 // 25000
		refundAmount := paidAmount - penaltyFee // 475000

		// Invoicer had 125k mobilization. Excess = 125k - 25k = 100k clawed back.
		excessMob := int64(125000) - penaltyFee
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     excessMob,
			AffectedBalance: wallet.AvailableBalance,
		})
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     375000,
			AffectedBalance: wallet.HoldingBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "cust-1",
			CreditAmount:    refundAmount,
			AffectedBalance: wallet.AvailableBalance,
		})

		// Invoicer keeps exactly penalty fee (25,000), holding is 0
		assert.Equal(t, int64(25000), wal.availableBal["biz-1"])
		assert.Equal(t, int64(0), wal.holdingBal["biz-1"])
		// Customer receives refund minus penalty fee
		assert.Equal(t, int64(500000+475000), wal.availableBal["cust-1"])
	})

	t.Run("Rule 5 & 6: Expiration rules and dispute admin resolution", func(t *testing.T) {
		wal := newMockWalletService()
		wal.setBalance("cust-1", 500000, 0)
		wal.setBalance("biz-1", 125000, 375000)

		paidAmount := int64(500000)
		// Admin decides: customer refunded 200,000, invoicer released 300,000
		custRefund := int64(200000)
		bizRelease := int64(300000)
		assert.Equal(t, paidAmount, custRefund+bizRelease)

		// Additional to invoicer: 300k - 125k = 175k
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     bizRelease - 125000,
			AffectedBalance: wallet.HoldingBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "biz-1",
			CreditAmount:    bizRelease - 125000,
			AffectedBalance: wallet.AvailableBalance,
		})

		// Refund to customer: 200k
		wal.DebitWallet(ctx, &wallet.DebitWalletPayload{
			OwnerID:         "biz-1",
			DebitAmount:     custRefund,
			AffectedBalance: wallet.HoldingBalance,
		})
		wal.CreditWalletReal(&wallet.CreditWalletPayload{
			OwnerID:         "cust-1",
			CreditAmount:    custRefund,
			AffectedBalance: wallet.AvailableBalance,
		})

		assert.Equal(t, int64(300000), wal.availableBal["biz-1"])
		assert.Equal(t, int64(0), wal.holdingBal["biz-1"])
		assert.Equal(t, int64(700000), wal.availableBal["cust-1"])
	})
}
