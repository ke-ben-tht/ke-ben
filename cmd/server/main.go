package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"keben/internal/api"
	"keben/internal/cli"
	"keben/internal/store"
)

const (
	defaultMemoryLimitBytes = 384 << 20
	defaultMaxConns         = 6000
	defaultIdleTimeout      = 60 * time.Second
	shutdownGraceTimeout    = 15 * time.Second
)

type limitListener struct {
	net.Listener
	sem    chan struct{}
	closed atomic.Bool
	done   chan struct{}
}

func newLimitListener(listener net.Listener, maxConns int) net.Listener {
	if maxConns <= 0 {
		return listener
	}
	return &limitListener{
		Listener: listener,
		sem:      make(chan struct{}, maxConns),
		done:     make(chan struct{}),
	}
}

func (l *limitListener) acquire() bool {
	if l.closed.Load() {
		return false
	}
	select {
	case <-l.done:
		return false
	case l.sem <- struct{}{}:
		return true
	}
}

func (l *limitListener) release() {
	<-l.sem
}

func (l *limitListener) Accept() (net.Conn, error) {
	if !l.acquire() {
		return nil, net.ErrClosed
	}
	conn, err := l.Listener.Accept()
	if err != nil {
		l.release()
		return nil, err
	}
	return &limitListenerConn{Conn: conn, listener: l}, nil
}

func (l *limitListener) Close() error {
	err := l.Listener.Close()
	if l.closed.CompareAndSwap(false, true) {
		close(l.done)
	}
	return err
}

type limitListenerConn struct {
	net.Conn
	listener *limitListener
	released atomic.Bool
}

func (c *limitListenerConn) Close() error {
	err := c.Conn.Close()
	if c.released.CompareAndSwap(false, true) {
		c.listener.release()
	}
	return err
}

func resolveMaxConns(log *slog.Logger) int {
	rawValue, set := os.LookupEnv("MAX_CONNS")
	if !set {
		return defaultMaxConns
	}
	trimmed := strings.TrimSpace(rawValue)
	if trimmed == "" {
		return defaultMaxConns
	}
	parsed, err := strconv.Atoi(trimmed)
	if err != nil || parsed <= 0 {
		if log != nil {
			log.Warn("invalid MAX_CONNS, using default", "value", rawValue, "default", defaultMaxConns)
		}
		return defaultMaxConns
	}
	return parsed
}

func countActiveTrustedProxies(values []string, set bool) int {
	if !set {
		return 2
	}
	cleaned := make([]string, 0, len(values))
	for _, rawValue := range values {
		trimmed := strings.TrimSpace(rawValue)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		return 0
	}
	if len(cleaned) == 1 && (strings.EqualFold(cleaned[0], "none") || strings.EqualFold(cleaned[0], "off")) {
		return 0
	}
	for _, item := range cleaned {
		if strings.EqualFold(item, "none") || strings.EqualFold(item, "off") {
			return 0
		}
		if strings.Contains(item, "/") {
			prefix, err := netip.ParsePrefix(item)
			if err != nil {
				return 0
			}
			if prefix.Addr().Is4In6() && prefix.Bits() < 96 {
				return 0
			}
			continue
		}
		if _, err := netip.ParseAddr(item); err != nil {
			return 0
		}
	}
	return len(cleaned)
}

func resolveDataDir() (string, error) {
	rawDir, set := os.LookupEnv("DATA_DIR")
	if !set {
		return "./data", nil
	}
	dataDir := strings.TrimSpace(rawDir)
	if dataDir == "" {
		return "", errors.New("DATA_DIR must not be empty")
	}
	return dataDir, nil
}

func runAdminCommand(args []string, stdout, stderr io.Writer) error {

	dataDir, dataDirErr := resolveDataDir()
	err := cli.RunAdmin(args, dataDir, stdout, stderr)
	if errors.Is(err, cli.ErrDataDirRequired) && dataDirErr != nil {
		return dataDirErr
	}
	return err
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "help", "--help", "-h":
			fmt.Println("Usage: ./keben [serve | admin <command>]")
			fmt.Println("       ./keben admin --help")
			return
		case "serve":
			if len(args) > 1 {
				fmt.Fprintln(os.Stderr, "serve uses environment variables HOST, PORT, and DATA_DIR")
				os.Exit(1)
			}
		case "admin":
			if err := runAdminCommand(args[1:], os.Stdout, os.Stderr); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q. Run ./keben --help.\n", args[0])
			os.Exit(1)
		}
	}

	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) == "" {
		debug.SetMemoryLimit(defaultMemoryLimitBytes)
	}

	dataDir, err := resolveDataDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	host := strings.TrimSpace(os.Getenv("HOST"))
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	listenAddr := net.JoinHostPort(host, port)
	maxConns := resolveMaxConns(log)

	st, err := store.New(dataDir)
	if err != nil {
		log.Error("store init failed", "err", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := st.Close(); closeErr != nil {
			log.Error("store close failed", "err", closeErr)
		}
	}()

	trustedRaw, trustedSet := os.LookupEnv("TRUSTED_PROXIES")
	var trustedProxies []string
	if trustedSet {
		trustedProxies = strings.Split(trustedRaw, ",")
	}
	trustedProxyCount := countActiveTrustedProxies(trustedProxies, trustedSet)
	apiHandler := api.NewWithConfig(st, log, api.Config{
		RedAlertWebhookURL: strings.TrimSpace(os.Getenv("RED_ALERT_WEBHOOK_URL")),
		TrustedProxies:     trustedProxies,
		TrustedProxiesSet:  trustedSet,
	})

	rawListener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Error("listen failed", "addr", listenAddr, "err", err)
		apiHandler.Close()
		_ = st.Close()
		os.Exit(1)
	}
	listener := newLimitListener(rawListener, maxConns)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           apiHandler.Routes(),
		ConnContext:       apiHandler.ConnContext,
		MaxHeaderBytes:    64 << 10,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       defaultIdleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	srv.RegisterOnShutdown(apiHandler.Shutdown)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Info(
			"server listening",
			"addr", listener.Addr().String(),
			"data_dir", dataDir,
			"max_conns", maxConns,
			"trusted_proxies_configured", trustedProxyCount,
		)
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Error("server error", "err", err)
			apiHandler.Close()
			_ = st.Close()
			os.Exit(1)
		}
		apiHandler.Close()
	case <-ctx.Done():
		log.Info("shutting down")
		shutCtx, cancel := context.WithTimeout(context.Background(), shutdownGraceTimeout)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			log.Error("shutdown error", "err", err)
			if closeErr := srv.Close(); closeErr != nil {
				log.Error("server force close error", "err", closeErr)
			}
		}
		apiHandler.Close()
	}
}
