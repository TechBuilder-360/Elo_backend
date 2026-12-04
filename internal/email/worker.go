package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"

	"github.com/Toflex/directory_v2/pkg/constant"
	"github.com/Toflex/directory_v2/pkg/errors"
	"github.com/Toflex/directory_v2/pkg/log"
	"github.com/Toflex/directory_v2/pkg/provider"
	"github.com/hibiken/asynq"
)

func GetEmailProvider(ctx context.Context, logger log.Entry) (IEmailProvider, error) {
	p := provider.NewService()

	serviceLocator, err := p.GetServiceByIdentifier(ctx, constant.EmailServiceIdentifier)
	if err != nil {
		logger.WithError(err).Error("failed to fetch email service provider")
		return nil, errors.New(errors.ErrFailed, "request failed")
	}

	activeProvider, ok := provider.GetProviderImpl(serviceLocator.ActiveProvider.Slug)
	if !ok {
		logger.Error("provider not supported for Email service")
		return nil, errors.New(errors.ErrFailed, "request failed")
	}

	providerImpl, ok := provider.ConformsTo[IEmailProvider](activeProvider)
	if !ok {
		logger.WithField("active provider", activeProvider.DisplayName()).Error("provider does not conform to Email provider interface")
		return nil, errors.New(errors.ErrFailed, "request failed")
	}

	return providerImpl, nil
}

func extractEmailTemplate(data interface{}, logger log.Entry, templateName string) (bytes.Buffer, error) {
	tmpl := template.Must(template.ParseFiles(fmt.Sprintf("static/email/%s.html", templateName)))
	var htmlContent bytes.Buffer

	err := tmpl.Execute(&htmlContent, data)
	if err != nil {
		logger.WithError(err).Error("failed to parse email template")
		return bytes.Buffer{}, errors.New(errors.ErrFailed, "request failed")
	}
	return htmlContent, nil
}

func HandleWelcomeEmailTask(ctx context.Context, t *asynq.Task) error {
	logger := log.LoggerInContext(ctx)

	var data WelcomeEmailPayload
	if err := json.Unmarshal(t.Payload(), &data); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}

	// Email delivery code ...
	impl, err := GetEmailProvider(ctx, logger)
	if err != nil {
		logger.WithError(err).Error("failed to get active email provider")
		return errors.New(errors.ErrFailed, "request failed")
	}

	htmlContent, err := extractEmailTemplate(data, logger, "welcome")
	if err != nil {
		return err
	}

	err = impl.Send(ctx, MailPayload{
		HTMLContent: htmlContent.String(),
		Subject:     "Welcome to ELO",
		To:          []Sender{{Email: data.ToMail, Name: data.ToName}},
	})

	return err
}

func HandleOTPEmailTask(ctx context.Context, t *asynq.Task) error {
	logger := log.LoggerInContext(ctx)

	var data OTPMailRequest
	if err := json.Unmarshal(t.Payload(), &data); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}

	// Email delivery code ...
	impl, err := GetEmailProvider(ctx, logger)
	if err != nil {
		logger.WithError(err).Error("failed to get active email provider")
		return errors.New(errors.ErrFailed, "request failed")
	}

	htmlContent, err := extractEmailTemplate(data, logger, "otp")
	if err != nil {
		return err
	}

	err = impl.Send(ctx, MailPayload{
		HTMLContent: htmlContent.String(),
		Subject:     "ELO OTP",
		To:          []Sender{{Email: data.ToMail, Name: data.ToName}},
	})

	return err
}

func HandleVericationEmailTask(ctx context.Context, t *asynq.Task) error {
	logger := log.LoggerInContext(ctx)

	var data VerificationMailPayload
	if err := json.Unmarshal(t.Payload(), &data); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}

	// Email delivery code ...
	impl, err := GetEmailProvider(ctx, logger)
	if err != nil {
		logger.WithError(err).Error("failed to get active email provider")
		return errors.New(errors.ErrFailed, "request failed")
	}

	htmlContent, err := extractEmailTemplate(data, logger, "user_verification")
	if err != nil {
		return err
	}

	err = impl.Send(ctx, MailPayload{
		HTMLContent: htmlContent.String(),
		Subject:     "Your Account Verification Status Has Been Updated",
		To:          []Sender{{Email: data.ToMail, Name: data.FullName}},
	})

	return err
}

func HandleInvoiceEmailTask(ctx context.Context, t *asynq.Task) error {
	logger := log.LoggerInContext(ctx)

	var data InvoiceEmailPayload
	if err := json.Unmarshal(t.Payload(), &data); err != nil {
		return fmt.Errorf("json.Unmarshal failed: %v: %w", err, asynq.SkipRetry)
	}

	impl, err := GetEmailProvider(ctx, logger)
	if err != nil {
		logger.WithError(err).Error("failed to get active email provider")
		return errors.New(errors.ErrFailed, "request failed")
	}

	htmlContent := fmt.Sprintf(`<!DOCTYPE html>
<html>
<body style="font-family: Arial, sans-serif; color: #333; line-height: 1.6; max-width: 600px; margin: 0 auto; padding: 20px;">
  <h2 style="color: #1a365d;">Invoice %s from %s</h2>
  <p>Hello %s,</p>
  <p>You have received a new invoice from <strong>%s</strong> for the total amount of <strong>%s %s</strong>.</p>
  <div style="background-color: #f7fafc; border-left: 4px solid #3182ce; padding: 15px; margin: 20px 0;">
    <p style="margin: 0 0 10px 0;"><strong>Invoice Terms & Settlement:</strong></p>
    <ul style="margin: 0; padding-left: 20px;">
      <li>%d%% of payment released to invoicer for project mobilization.</li>
      <li>%d%% held safely in holding balance until work is confirmed completed.</li>
    </ul>
  </div>
  <p>Please find the official PDF invoice attached to this email.</p>
  <p>To make payment, log in to your ELO account, navigate to your wallet, and authorize payment for reference <strong>%s</strong>.</p>
  <p style="margin-top: 30px; font-size: 12px; color: #718096;">Sent by ELO Invoicing System.</p>
</body>
</html>`,
		data.InvoiceReference, data.InvoicerName, data.ToName, data.InvoicerName,
		data.Currency, data.TotalAmount, data.MobilizationPercent, 100-data.MobilizationPercent,
		data.InvoiceReference)

	var attachments []Attachment
	if data.PDFAttachmentBase64 != "" {
		attachments = append(attachments, Attachment{
			Content: data.PDFAttachmentBase64,
			Name:    fmt.Sprintf("invoice-%s.pdf", data.InvoiceReference),
		})
	}

	err = impl.Send(ctx, MailPayload{
		HTMLContent: htmlContent,
		Subject:     fmt.Sprintf("Invoice %s from %s", data.InvoiceReference, data.InvoicerName),
		To:          []Sender{{Email: data.ToMail, Name: data.ToName}},
		Attachments: attachments,
	})

	return err
}
