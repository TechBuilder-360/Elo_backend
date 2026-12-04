package invoice

import (
	"github.com/Toflex/directory_v2/pkg/configuration"
	"github.com/samber/do/v2"
	"go.temporal.io/sdk/worker"
)

func RegisterTemporalWorker(i do.Injector, activities *InvoiceActivities) {
	defer func() {
		if r := recover(); r != nil {
			return
		}
	}()

	w, err := do.Invoke[worker.Worker](i)
	if err != nil || w == nil {
		return
	}

	w.RegisterWorkflow(InvoiceFulfillmentWorkflow)

	w.RegisterActivity(activities.SendCustomerReminderActivity)
	w.RegisterActivity(activities.AutoCompleteInvoiceActivity)
	w.RegisterActivity(activities.NotifyAdminDisputeExpiredActivity)
	_ = configuration.Instance.TemporalWorker
}
