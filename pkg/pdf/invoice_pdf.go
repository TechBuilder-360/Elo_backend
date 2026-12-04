package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

// InvoicePDFItem represents an item displayed in the invoice PDF table.
type InvoicePDFItem struct {
	Index       int
	Description string
	Quantity    int
	UnitPrice   string
	TotalAmount string
	Status      string
}

// InvoicePDFData contains all data required to generate an invoice PDF.
type InvoicePDFData struct {
	InvoiceReference           string
	Title                      string
	Description                string
	Currency                   string
	TotalAmount                string
	PaidAmount                 string
	MobilizationPercentage     int
	MobilizationAmount         string
	HoldingAmount              string
	CancellationFeePercentage  int
	PaymentStatus              string
	FulfillmentStatus          string
	InvoicerName               string
	InvoicerEmail              string
	RecipientName              string
	RecipientEmail             string
	IssuedAt                   time.Time
	DueAt                      *time.Time
	Terms                      string
	Items                      []InvoicePDFItem
}

// GenerateInvoicePDF generates standard PDF 1.4 binary data for an invoice.
func GenerateInvoicePDF(data *InvoicePDFData) ([]byte, error) {
	if data == nil {
		return nil, fmt.Errorf("invoice data cannot be nil")
	}

	var stream bytes.Buffer

	// Coordinate System: A4 is 595.28 pt wide x 841.89 pt high.
	// Top is y=841.89. Left margin 40, right margin 555.28.
	margin := 40.0
	pageWidth := 595.28
	top := 800.0

	// 1. Header Banner Background (dark slate / navy)
	drawRect(&stream, margin, top-55, pageWidth-2*margin, 65, 0.1, 0.15, 0.25, true)

	// Header Text
	title := "INVOICE"
	if data.Title != "" {
		title = fmt.Sprintf("INVOICE: %s", data.Title)
	}
	drawText(&stream, "F2", 18, margin+15, top-20, title, 1, 1, 1)
	drawText(&stream, "F1", 10, margin+15, top-40, fmt.Sprintf("Ref: %s", data.InvoiceReference), 0.85, 0.9, 0.95)

	// Status badge in top right
	statusText := fmt.Sprintf("[%s / %s]", data.PaymentStatus, data.FulfillmentStatus)
	drawText(&stream, "F2", 10, pageWidth-margin-170, top-20, statusText, 1, 0.85, 0.2)
	drawText(&stream, "F1", 9, pageWidth-margin-170, top-40, fmt.Sprintf("Issued: %s", data.IssuedAt.Format("02 Jan 2006")), 0.9, 0.9, 0.9)

	cursorY := top - 80

	// 2. Invoicer & Recipient Columns
	col2 := 320.0

	// Invoicer Info (Left)
	drawText(&stream, "F2", 11, margin, cursorY, "FROM (INVOICER):", 0.15, 0.2, 0.3)
	cursorY -= 15
	drawText(&stream, "F1", 10, margin, cursorY, data.InvoicerName, 0.2, 0.2, 0.2)
	cursorY -= 14
	drawText(&stream, "F1", 9, margin, cursorY, data.InvoicerEmail, 0.4, 0.4, 0.4)

	// Recipient Info (Right)
	rCursorY := top - 80
	drawText(&stream, "F2", 11, col2, rCursorY, "BILL TO (CLIENT):", 0.15, 0.2, 0.3)
	rCursorY -= 15
	drawText(&stream, "F1", 10, col2, rCursorY, data.RecipientName, 0.2, 0.2, 0.2)
	rCursorY -= 14
	drawText(&stream, "F1", 9, col2, rCursorY, data.RecipientEmail, 0.4, 0.4, 0.4)
	if data.DueAt != nil {
		rCursorY -= 14
		drawText(&stream, "F1", 9, col2, rCursorY, fmt.Sprintf("Due Date: %s", data.DueAt.Format("02 Jan 2006")), 0.8, 0.2, 0.2)
	}

	if rCursorY < cursorY {
		cursorY = rCursorY
	}
	cursorY -= 20

	// Separator Line
	drawLine(&stream, margin, cursorY, pageWidth-margin, cursorY, 0.85, 0.85, 0.85, 1)
	cursorY -= 18

	// 3. Terms & Settlement Box
	termsBoxHeight := 58.0
	drawRect(&stream, margin, cursorY-termsBoxHeight+12, pageWidth-2*margin, termsBoxHeight, 0.95, 0.97, 1.0, true)
	drawRect(&stream, margin, cursorY-termsBoxHeight+12, pageWidth-2*margin, termsBoxHeight, 0.75, 0.82, 0.95, false)

	drawText(&stream, "F2", 10, margin+10, cursorY, "Settlement Terms & Completion Policy:", 0.1, 0.2, 0.4)
	cursorY -= 14
	termsLine1 := fmt.Sprintf("- Project Mobilization: %d%% released to invoicer available balance upon payment.", data.MobilizationPercentage)
	drawText(&stream, "F1", 9, margin+15, cursorY, termsLine1, 0.2, 0.2, 0.2)
	cursorY -= 13
	termsLine2 := fmt.Sprintf("- Holding Balance: %d%% held in wallet until mutual fulfillment confirmation.", 100-data.MobilizationPercentage)
	drawText(&stream, "F1", 9, margin+15, cursorY, termsLine2, 0.2, 0.2, 0.2)
	cursorY -= 13
	termsLine3 := fmt.Sprintf("- Cancellation Penalty: %d%% fee deducted if customer cancels after payment.", data.CancellationFeePercentage)
	drawText(&stream, "F1", 9, margin+15, cursorY, termsLine3, 0.2, 0.2, 0.2)

	cursorY -= 22

	// 4. Line Items Table
	// Table Header
	drawRect(&stream, margin, cursorY-14, pageWidth-2*margin, 20, 0.2, 0.25, 0.35, true)
	drawText(&stream, "F2", 9, margin+10, cursorY, "#", 1, 1, 1)
	drawText(&stream, "F2", 9, margin+35, cursorY, "Description", 1, 1, 1)
	drawText(&stream, "F2", 9, margin+270, cursorY, "Qty", 1, 1, 1)
	drawText(&stream, "F2", 9, margin+320, cursorY, "Unit Price", 1, 1, 1)
	drawText(&stream, "F2", 9, margin+420, cursorY, "Total", 1, 1, 1)

	cursorY -= 22

	// Table Rows
	for i, item := range data.Items {
		idx := item.Index
		if idx == 0 {
			idx = i + 1
		}
		// Alternating background
		if i%2 == 1 {
			drawRect(&stream, margin, cursorY-10, pageWidth-2*margin, 16, 0.97, 0.97, 0.97, true)
		}

		desc := item.Description
		if len(desc) > 38 {
			desc = desc[:35] + "..."
		}

		drawText(&stream, "F1", 9, margin+10, cursorY, fmt.Sprintf("%d", idx), 0.3, 0.3, 0.3)
		drawText(&stream, "F1", 9, margin+35, cursorY, desc, 0.2, 0.2, 0.2)
		drawText(&stream, "F1", 9, margin+270, cursorY, fmt.Sprintf("%d", item.Quantity), 0.3, 0.3, 0.3)
		drawText(&stream, "F1", 9, margin+320, cursorY, item.UnitPrice, 0.3, 0.3, 0.3)
		drawText(&stream, "F1", 9, margin+420, cursorY, item.TotalAmount, 0.2, 0.2, 0.2)

		cursorY -= 17
	}

	// Table Bottom Line
	drawLine(&stream, margin, cursorY+4, pageWidth-margin, cursorY+4, 0.8, 0.8, 0.8, 1)
	cursorY -= 10

	// 5. Totals & Balance Breakdown (Right aligned box)
	summaryBoxX := 310.0
	summaryBoxW := pageWidth - margin - summaryBoxX

	drawRect(&stream, summaryBoxX, cursorY-65, summaryBoxW, 75, 0.96, 0.97, 0.98, true)
	drawRect(&stream, summaryBoxX, cursorY-65, summaryBoxW, 75, 0.85, 0.85, 0.85, false)

	sY := cursorY
	drawText(&stream, "F2", 11, summaryBoxX+10, sY, "Total Invoice Amount:", 0.1, 0.1, 0.1)
	drawText(&stream, "F2", 11, summaryBoxX+140, sY, fmt.Sprintf("%s %s", data.Currency, data.TotalAmount), 0.1, 0.1, 0.1)
	sY -= 16

	if data.MobilizationAmount != "" {
		drawText(&stream, "F1", 9, summaryBoxX+10, sY, fmt.Sprintf("Mobilization (%d%%):", data.MobilizationPercentage), 0.3, 0.3, 0.3)
		drawText(&stream, "F1", 9, summaryBoxX+140, sY, fmt.Sprintf("%s %s", data.Currency, data.MobilizationAmount), 0.2, 0.5, 0.2)
		sY -= 14
	}

	if data.HoldingAmount != "" {
		drawText(&stream, "F1", 9, summaryBoxX+10, sY, fmt.Sprintf("Holding Balance (%d%%):", 100-data.MobilizationPercentage), 0.3, 0.3, 0.3)
		drawText(&stream, "F1", 9, summaryBoxX+140, sY, fmt.Sprintf("%s %s", data.Currency, data.HoldingAmount), 0.2, 0.3, 0.6)
		sY -= 14
	}

	if data.PaidAmount != "" && data.PaidAmount != "0.00" && data.PaidAmount != "0" {
		drawText(&stream, "F2", 9, summaryBoxX+10, sY, "Paid Amount:", 0.1, 0.5, 0.2)
		drawText(&stream, "F2", 9, summaryBoxX+140, sY, fmt.Sprintf("%s %s", data.Currency, data.PaidAmount), 0.1, 0.5, 0.2)
		sY -= 14
	}

	cursorY -= 80

	// 6. Notes / Custom Terms Section
	if data.Terms != "" {
		drawText(&stream, "F2", 10, margin, cursorY, "Terms & Notes:", 0.2, 0.2, 0.2)
		cursorY -= 14
		drawText(&stream, "F1", 8, margin, cursorY, data.Terms, 0.4, 0.4, 0.4)
		cursorY -= 20
	}

	// 7. Payment Instructions & Footer
	drawLine(&stream, margin, 70, pageWidth-margin, 70, 0.85, 0.85, 0.85, 1)
	drawText(&stream, "F2", 8, margin, 55, "Payment Method: ELO Wallet Transfer", 0.3, 0.3, 0.3)
	drawText(&stream, "F1", 8, margin, 42, "Log in to your ELO platform account, fund your wallet, and authorize payment for this invoice reference.", 0.45, 0.45, 0.45)
	drawText(&stream, "F1", 8, pageWidth-margin-150, 42, "Generated securely by ELO System", 0.55, 0.55, 0.55)

	contentStream := stream.Bytes()

	// Assemble PDF Objects
	var pdf bytes.Buffer
	var offsets []int

	pdf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	// Obj 1: Catalog
	offsets = append(offsets, pdf.Len())
	pdf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// Obj 2: Pages
	offsets = append(offsets, pdf.Len())
	pdf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")

	// Obj 3: Page
	offsets = append(offsets, pdf.Len())
	pdf.WriteString("3 0 obj\n<<\n  /Type /Page\n  /Parent 2 0 R\n  /MediaBox [0 0 595.28 841.89]\n  /Resources <<\n    /Font <<\n      /F1 4 0 R\n      /F2 5 0 R\n    >>\n  >>\n  /Contents 6 0 R\n>>\nendobj\n")

	// Obj 4: Font F1 (Helvetica)
	offsets = append(offsets, pdf.Len())
	pdf.WriteString("4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")

	// Obj 5: Font F2 (Helvetica-Bold)
	offsets = append(offsets, pdf.Len())
	pdf.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>\nendobj\n")

	// Obj 6: Content Stream
	offsets = append(offsets, pdf.Len())
	fmt.Fprintf(&pdf, "6 0 obj\n<< /Length %d >>\nstream\n", len(contentStream))
	pdf.Write(contentStream)
	pdf.WriteString("\nendstream\nendobj\n")

	// XREF Table
	xrefOffset := pdf.Len()
	pdf.WriteString("xref\n")
	fmt.Fprintf(&pdf, "0 %d\n", len(offsets)+1)
	pdf.WriteString("0000000000 65535 f \n")
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}

	// Trailer
	pdf.WriteString("trailer\n<<\n")
	fmt.Fprintf(&pdf, "  /Size %d\n", len(offsets)+1)
	pdf.WriteString("  /Root 1 0 R\n>>\n")
	pdf.WriteString("startxref\n")
	fmt.Fprintf(&pdf, "%d\n", xrefOffset)
	pdf.WriteString("%%EOF\n")

	return pdf.Bytes(), nil
}

func escapePDFText(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	return s
}

func drawText(b *bytes.Buffer, font string, size float64, x, y float64, text string, r, g, bColor float64) {
	fmt.Fprintf(b, "BT /%s %.2f Tf %.3f %.3f %.3f rg 1 0 0 1 %.2f %.2f Tm (%s) Tj ET\n",
		font, size, r, g, bColor, x, y, escapePDFText(text))
}

func drawRect(b *bytes.Buffer, x, y, w, h float64, r, g, bColor float64, fill bool) {
	if fill {
		fmt.Fprintf(b, "q %.3f %.3f %.3f rg %.2f %.2f %.2f %.2f re f Q\n",
			r, g, bColor, x, y, w, h)
	} else {
		fmt.Fprintf(b, "q %.3f %.3f %.3f RG 1 w %.2f %.2f %.2f %.2f re s Q\n",
			r, g, bColor, x, y, w, h)
	}
}

func drawLine(b *bytes.Buffer, x1, y1, x2, y2 float64, r, g, bColor float64, width float64) {
	fmt.Fprintf(b, "q %.3f %.3f %.3f RG %.2f w %.2f %.2f m %.2f %.2f l s Q\n",
		r, g, bColor, width, x1, y1, x2, y2)
}
