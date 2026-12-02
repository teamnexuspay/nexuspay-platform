// SPDX-License-Identifier: Apache-2.0

// Package run wires configuration, the ledger and the chosen modules into a server.
package run

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/teamnexuspay/nexuspay-platform/internal/gateway/core"
	"github.com/teamnexuspay/nexuspay-platform/internal/gateway/destination"
	"github.com/teamnexuspay/nexuspay-platform/internal/gateway/fabric"
	"github.com/teamnexuspay/nexuspay-platform/internal/gateway/source"
)

// Modules selects what a binary runs.
type Modules int

const (
	Source Modules = 1 << iota
	Destination
)

// Main runs the gateway until SIGINT or SIGTERM.
func Main(mods Modules) {
	cfgPath := flag.String("config", envOr("GATEWAY_CONFIG", "/etc/nexuspay/gateway.json"), "configuration file")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := serve(*cfgPath, mods, log); err != nil {
		log.Error("gateway stopped", "err", err)
		os.Exit(1)
	}
}

func serve(path string, mods Modules, log *slog.Logger) error {
	cfg, err := core.LoadConfig(path)
	if err != nil {
		return err
	}
	ledger, err := fabric.Open(cfg)
	if err != nil {
		return err
	}
	defer ledger.Close()
	del, err := core.NewDeliverer(cfg, log)
	if err != nil {
		return err
	}
	dir := core.NewDirectory(cfg.Orgs)
	mux := http.NewServeMux()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	eventsMSP := cfg.Fabric.EventsMSP
	if eventsMSP == "" && len(cfg.Orgs) > 0 {
		eventsMSP = cfg.Orgs[0].MSP
	}
	secret := []byte(os.Getenv(cfg.Reports.SecretEnv))
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return err
		}
		log.Warn("no report link secret configured: using a random one (links work only on this replica)")
	}
	(&core.Shared{L: ledger, Dir: dir, Log: log, EventsMSP: eventsMSP, LinkSecret: secret, BaseURL: cfg.Reports.BaseURL}).Routes(mux)
	if mods&Source != 0 {
		m := &source.Module{L: ledger, Dir: dir, Deliver: del, Log: log.With("module", "source"), Now: time.Now}
		m.Routes(mux)
		go m.Run(ctx, "source")
	}
	if mods&Destination != 0 {
		m := &destination.Module{L: ledger, Dir: dir, Deliver: del, Log: log.With("module", "destination"), Interval: time.Duration(cfg.TimerInterval)}
		if cfg.Hub != nil {
			m.HubMSP = cfg.Hub.MSP
		}
		m.Routes(mux)
		go m.Run(ctx, "destination")
	}

	tc := &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert}
	ca, err := os.ReadFile(cfg.TLS.ClientCA)
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return errors.New("tls.clientCa holds no certificates")
	}
	tc.ClientCAs = pool
	srv := &http.Server{Addr: cfg.Listen, Handler: mux, TLSConfig: tc, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Info("gateway listening", "addr", cfg.Listen, "source", mods&Source != 0, "destination", mods&Destination != 0)
	if err := srv.ListenAndServeTLS(cfg.TLS.Cert, cfg.TLS.Key); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
