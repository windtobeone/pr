package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"netops-bastion/internal/config"
	"netops-bastion/internal/crypto"
	"netops-bastion/internal/db"
	"netops-bastion/internal/server"
)

// Version is injected at build time via -ldflags "-X main.Version=...".
var Version = "dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	store, err := db.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("database error: %v", err)
	}
	defer store.Close()

	srv, err := server.New(cfg, store)
	if err != nil {
		log.Fatalf("server init error: %v", err)
	}

	http2Cfg := &http.HTTP2Config{
		SendPingTimeout:  25 * time.Second,
		PingTimeout:      10 * time.Second,
		WriteByteTimeout: 30 * time.Second,
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		HTTP2:             http2Cfg,
	}

	var tlsServer *http.Server
	if cfg.TLSListenAddr != "" {
		cert, desc, certErr := crypto.EnsureTLSCertificate(
			cfg.DataDir,
			cfg.TLSCertFile,
			cfg.TLSKeyFile,
			cfg.AutoSelfSignedTLS,
			cfg.TLSExtraHosts,
		)
		if certErr != nil {
			log.Fatalf("tls init error: %v", certErr)
		}
		tlsServer = &http.Server{
			Addr:              cfg.TLSListenAddr,
			Handler:           srv.Handler(),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
			HTTP2:             http2Cfg,
			TLSConfig: &tls.Config{
				Certificates: []tls.Certificate{cert},
				MinVersion:   tls.VersionTLS12,
			},
		}
		go func() {
			log.Printf("NetOps Bastion HTTPS listening on %s (%s)", cfg.TLSListenAddr, desc)
			if err := tlsServer.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("tls listen error: %v", err)
			}
		}()
	}

	go func() {
		log.Printf("NetOps Bastion %s HTTP listening on %s (data_dir=%s)", Version, cfg.ListenAddr, cfg.DataDir)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("Shutting down gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("http shutdown error: %v", err)
	}
	if tlsServer != nil {
		if err := tlsServer.Shutdown(ctx); err != nil {
			log.Printf("tls shutdown error: %v", err)
		}
	}
}
