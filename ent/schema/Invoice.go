package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// InvoiceItem holds line item details stored in Invoice.items.
type InvoiceItem struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int64  `json:"unit_price"`
	TotalAmount int64  `json:"total_amount"`
	Status      string `json:"status"` // PENDING, COMPLETED, UNDONE
}

// Invoice holds the schema definition for the Invoice entity.
type Invoice struct {
	ent.Schema
}

func (Invoice) Mixin() []ent.Mixin {
	return []ent.Mixin{
		BaseMixin{},
	}
}

func (Invoice) Fields() []ent.Field {
	return []ent.Field{
		field.String("reference").Unique(),

		field.Enum("status").
			Values("PENDING", "PAID", "FAILED", "VOID", "REFUNDED", "PARTIALLY_REFUNDED", "CANCELLED").
			Default("PENDING"),

		field.Enum("payment_status").
			Values("UNPAID", "PAID", "PARTIALLY_REFUNDED", "REFUNDED", "CANCELLED").
			Default("UNPAID"),

		field.Enum("fulfillment_status").
			Values("PENDING_PAYMENT", "IN_PROGRESS", "COMPLETED", "DISPUTED", "RESOLVED", "CANCELLED").
			Default("PENDING_PAYMENT"),

		field.Int64("amount"), // gross, before fees
		field.String("currency").NotEmpty(),

		field.String("invoicer_owner_id").NotEmpty(),
		field.String("recipient_owner_id").Optional().Nillable(),
		field.String("recipient_email").NotEmpty(),
		field.String("recipient_name").NotEmpty(),
		field.String("title").Optional(),
		field.String("description").Optional(),
		field.String("terms").Optional(),

		field.Int("mobilization_percentage").Default(0),     // e.g. 25 for 25%
		field.Int("cancellation_fee_percentage").Default(5), // e.g. 5 for 5%

		field.Int64("paid_amount").Default(0),
		field.Int64("mobilization_amount").Default(0),
		field.Int64("holding_amount").Default(0),
		field.Int64("refunded_amount").Default(0),
		field.Int64("settled_amount").Default(0),
		field.Int64("cancellation_fee_amount").Default(0),

		field.Bool("invoicer_confirmed").Default(false),
		field.Time("invoicer_confirmed_at").Optional().Nillable(),

		field.Bool("customer_confirmed").Default(false),
		field.Time("customer_confirmed_at").Optional().Nillable(),

		field.Bool("customer_disputed").Default(false),
		field.String("customer_dispute_reason").Optional(),
		field.Time("customer_disputed_at").Optional().Nillable(),

		field.Time("grace_period_expires_at").Optional().Nillable(),
		field.Time("dispute_period_expires_at").Optional().Nillable(),

		field.String("admin_resolution").Optional(),
		field.String("workflow_id").Optional(),

		field.JSON("items", []InvoiceItem{}).Optional(),

		field.Time("period_start").Optional().Nillable(),
		field.Time("period_end").Optional().Nillable(),

		field.Time("due_at").Optional().Nillable(),
		field.Time("paid_at").Optional().Nillable(),
		field.Time("completed_at").Optional().Nillable(),
		field.Time("cancelled_at").Optional().Nillable(),
	}
}

func (Invoice) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("subscription", Subscription.Type).
			Ref("invoices").
			Unique(),

		edge.From("transaction", Transaction.Type).
			Ref("invoice").
			Unique(),
	}
}

func (Invoice) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("reference").Unique(),
		index.Fields("invoicer_owner_id"),
		index.Fields("recipient_owner_id"),
		index.Fields("payment_status"),
		index.Fields("fulfillment_status"),
	}
}
