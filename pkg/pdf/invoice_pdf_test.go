package pdf

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateInvoicePDF(t *testing.T) {
	dueDate := time.Now().AddDate(0, 0, 14)
	data := &InvoicePDFData{
		InvoiceReference:          "INV-20261126-001",
		Title:                     "Web Application Development",
		Description:               "Full-stack development services",
		Currency:                  "USD",
		TotalAmount:               "5,000.00",
		PaidAmount:                "0.00",
		MobilizationPercentage:    25,
		MobilizationAmount:        "1,250.00",
		HoldingAmount:             "3,750.00",
		CancellationFeePercentage: 5,
		PaymentStatus:             "UNPAID",
		FulfillmentStatus:         "PENDING_PAYMENT",
		InvoicerName:              "Tech Builder Agency",
		InvoicerEmail:             "billing@techbuilder.com",
		RecipientName:             "Acme Corp Client",
		RecipientEmail:            "finance@acme.org",
		IssuedAt:                  time.Now(),
		DueAt:                     &dueDate,
		Terms:                     "Payment via ELO wallet. Milestone release applies.",
		Items: []InvoicePDFItem{
			{Index: 1, Description: "Frontend UI implementation", Quantity: 1, UnitPrice: "2,000.00", TotalAmount: "2,000.00", Status: "PENDING"},
			{Index: 2, Description: "Backend API and database", Quantity: 1, UnitPrice: "2,000.00", TotalAmount: "2,000.00", Status: "PENDING"},
			{Index: 3, Description: "Deployment & QA testing", Quantity: 1, UnitPrice: "1,000.00", TotalAmount: "1,000.00", Status: "PENDING"},
		},
	}

	pdfBytes, err := GenerateInvoicePDF(data)
	require.NoError(t, err)
	assert.NotEmpty(t, pdfBytes)

	// Verify standard PDF header and trailer
	pdfStr := string(pdfBytes)
	assert.True(t, strings.HasPrefix(pdfStr, "%PDF-1.4"))
	assert.True(t, strings.Contains(pdfStr, "%%EOF"))
	assert.True(t, strings.Contains(pdfStr, "INV-20261126-001"))
	assert.True(t, strings.Contains(pdfStr, "Tech Builder Agency"))
	assert.True(t, strings.Contains(pdfStr, "Acme Corp Client"))
}
