// Command gateway runs the SendOnce HTTP server. All settings come from
// environment variables; see deploy/compose.yml.
package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/Adeeshalytics/SendOnce/gateway"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tokens := gateway.Tokens{}
	if err := errors.Join(tokens.Add(os.Getenv("GATEWAY_CALLERS"), gateway.Caller),
		tokens.Add(os.Getenv("GATEWAY_AUDITORS"), gateway.Auditor),
		tokens.Add(os.Getenv("GATEWAY_REVIEWERS"), gateway.Reviewer)); err != nil {
		return err
	}

	cfg := gateway.DefaultConfig()
	var recoverEvery time.Duration
	if err := errors.Join(
		duration("SEND_TIMEOUT", &cfg.SendTimeout), duration("LEASE", &cfg.Lease),
		duration("MARGIN", &cfg.Margin), duration("CHECK_EVERY", &cfg.CheckEvery),
		duration("RECOVER_EVERY", &recoverEvery)); err != nil {
		return err
	}

	var store gateway.Store
	switch os.Getenv("STORE") {
	case "firestore":
		client, err := firestore.NewClient(ctx, cmp.Or(os.Getenv("FIRESTORE_PROJECT"), firestore.DetectProjectID))
		if err != nil {
			return err
		}
		defer client.Close()
		store = gateway.NewFirestoreStore(client, "actions")
	case "memory":
		log.Warn("using in-memory storage: a restart loses every record")
		store = gateway.NewMemStore()
	default:
		return errors.New("STORE must be firestore or memory")
	}

	fakepay := os.Getenv("FAKEPAY_URL")
	if fakepay == "" {
		return errors.New("FAKEPAY_URL is required")
	}
	engine, err := gateway.NewEngine(store, map[string]gateway.Provider{
		"fakepay":        gateway.NewFakepay(fakepay, true),
		"fakepay-nokeys": gateway.NewFakepay(fakepay, false),
	}, cfg, func() time.Time { return time.Now().UTC() })
	if err != nil {
		return err
	}

	// On Cloud Run leave RECOVER_EVERY unset and call POST /v1/recover instead,
	// because there is no CPU between requests.
	if recoverEvery > 0 {
		go func() {
			for range time.Tick(recoverEvery) {
				if _, err := engine.Recover(ctx); err != nil {
					log.Error("recovery failed", "error", err)
				}
			}
		}()
	}

	srv := &http.Server{Addr: ":" + cmp.Or(os.Getenv("PORT"), "8090"),
		Handler: gateway.NewHandler(engine, tokens, log), ReadHeaderTimeout: 5 * time.Second}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		<-ctx.Done()
		// Let running provider calls finish before exiting.
		grace, cancel := context.WithTimeout(context.Background(), cfg.SendTimeout+5*time.Second)
		defer cancel()
		_ = srv.Shutdown(grace)
	}()
	log.Info("gateway listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-drained // ListenAndServe returns before Shutdown has finished
	return nil
}

func duration(name string, into *time.Duration) error {
	v := os.Getenv(name)
	if v == "" {
		return nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return errors.New(name + " must be a positive duration, such as 10s")
	}
	*into = d
	return nil
}
