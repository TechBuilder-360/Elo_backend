package email

import "context"

type WelcomeEmailPayload struct {
	ToMail   string
	ToName   string
	FullName string
}

type OTPMailRequest struct {
	ToMail string
	ToName string
	OTP    string
}

type Attachment struct {
	Content string `json:"content"` // base64 encoded string
	Name    string `json:"name"`
}

type MailPayload struct {
	HTMLContent string       `json:"htmlContent"`
	Subject     string       `json:"subject"`
	To          []Sender     `json:"to"`
	Attachments []Attachment `json:"attachment,omitempty"`
}

type VerificationMailPayload struct {
	ToMail             string
	FullName           string
	VerificationStatus string
	StatusMessage      string
	DashboardURL       string
}

type InvoiceEmailPayload struct {
	ToMail              string `json:"to_mail"`
	ToName              string `json:"to_name"`
	InvoicerName        string `json:"invoicer_name"`
	InvoiceReference    string `json:"invoice_reference"`
	Currency            string `json:"currency"`
	TotalAmount         string `json:"total_amount"`
	MobilizationPercent int    `json:"mobilization_percent"`
	PDFAttachmentBase64 string `json:"pdf_attachment_base64"`
}

type Sender struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type IEmailProvider interface {
	Send(context.Context, MailPayload) error
}
