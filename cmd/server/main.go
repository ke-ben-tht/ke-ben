package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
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
	defaultListenHost       = "127.0.0.1"
	defaultListenPort       = "8080"
	defaultMemoryLimitBytes = 384 << 20
	defaultMaxConns         = 6000
	defaultIdleTimeout      = 90 * time.Second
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

func (c *limitListenerConn) NetConn() net.Conn {
	return c.Conn
}

func (c *limitListenerConn) ReadFrom(r io.Reader) (int64, error) {
	if rf, ok := c.Conn.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(c.Conn, r)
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

func resolveListenAddr() string {
	host := strings.TrimSpace(os.Getenv("HOST"))
	if host == "" {
		host = defaultListenHost
	}
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = defaultListenPort
	}
	return net.JoinHostPort(host, port)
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

func newHTTPServer(listenAddr string, apiHandler *api.Handler, log *slog.Logger) *http.Server {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{
		Addr:        listenAddr,
		Handler:     apiHandler.Routes(),
		ConnContext: apiHandler.ConnContext,
		Protocols:   protocols,
		HTTP2: &http.HTTP2Config{
			MaxConcurrentStreams:          1024,
			WriteByteTimeout:              10 * time.Second,
			SendPingTimeout:               30 * time.Second,
			PingTimeout:                   15 * time.Second,
			MaxReceiveBufferPerConnection: 256 << 10,
			MaxReceiveBufferPerStream:     64 << 10,
		},
		MaxHeaderBytes:    64 << 10,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       defaultIdleTimeout,
	}
	if log != nil {
		srv.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelWarn)
	}
	srv.RegisterOnShutdown(apiHandler.Shutdown)
	return srv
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

	listenAddr := resolveListenAddr()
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
	apiHandler := api.NewWithConfig(st, log, api.Config{
		RedAlertWebhookURL: strings.TrimSpace(os.Getenv("RED_ALERT_WEBHOOK_URL")),
		TrustedProxies:     trustedProxies,
		TrustedProxiesSet:  trustedSet,
	})
	trustedProxyCount := apiHandler.TrustedProxyCount()

	rawListener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Error("listen failed", "addr", listenAddr, "err", err)
		apiHandler.Close()
		_ = st.Close()
		os.Exit(1)
	}
	listener := newLimitListener(rawListener, maxConns)

	srv := newHTTPServer(listenAddr, apiHandler, log)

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
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGraceTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Error("shutdown error", "err", err)
			if closeErr := srv.Close(); closeErr != nil {
				log.Error("server force close error", "err", closeErr)
			}
		}
		apiHandler.Close()
	}
}
