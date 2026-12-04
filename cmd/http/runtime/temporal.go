package runtime

import (
	"crypto/tls"

	"github.com/Toflex/directory_v2/pkg/configuration"
	"github.com/Toflex/directory_v2/pkg/log"
	"github.com/samber/do/v2"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func initializeTemporal(i do.Injector) {
	var c client.Client
	var w worker.Worker
	var err error

	clientOptions := client.Options{
		HostPort:  configuration.Instance.TemporalURL,
		Namespace: configuration.Instance.TemporalNamespace,
	}

	if configuration.Instance.TemporalUseTTL {
		clientOptions.ConnectionOptions = client.ConnectionOptions{TLS: &tls.Config{InsecureSkipVerify: true}}
		clientOptions.Credentials = client.NewAPIKeyStaticCredentials(configuration.Instance.TemporalAPIKey)
	}

	c, err = client.Dial(clientOptions)
	if err != nil {
		log.WithError(err).Warning("Unable to create temporal client; skipping worker")
	} else {
		w = worker.New(c, configuration.Instance.TemporalWorker, worker.Options{})
		// Start the worker in a goroutine so it doesn't block initialization.
		go func() {
			if err := w.Run(worker.InterruptCh()); err != nil {
				log.WithError(err).Warning("Unable to start temporal worker")
			}
		}()
	}

	// Register Temporal client on DI
	do.Provide(i, func(injector do.Injector) (client.Client, error) {
		return c, nil
	})

	// Register Worker on DI
	do.Provide(i, func(injector do.Injector) (worker.Worker, error) {
		return w, nil
	})
}
