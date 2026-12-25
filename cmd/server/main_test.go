package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"keben/internal/api"
)

func TestResolveDataDir(t *testing.T) {
	t.Run("unset defaults to ./data", func(t *testing.T) {
		t.Setenv("DATA_DIR", "placeholder")
		if err := os.Unsetenv("DATA_DIR"); err != nil {
			t.Fatalf("Unsetenv(DATA_DIR) error = %v", err)
		}

		dir, err := resolveDataDir()
		if err != nil {
			t.Fatalf("resolveDataDir() error = %v, want nil", err)
		}
		if dir != "./data" {
			t.Fatalf("resolveDataDir() = %q, want %q", dir, "./data")
		}
	})

	t.Run("empty string returns error", func(t *testing.T) {
		t.Setenv("DATA_DIR", "")

		if _, err := resolveDataDir(); err == nil {
			t.Fatal("resolveDataDir() error = nil, want non-nil")
		}
	})

	t.Run("whitespace returns error", func(t *testing.T) {
		t.Setenv("DATA_DIR", "   \t\n  ")

		if _, err := resolveDataDir(); err == nil {
			t.Fatal("resolveDataDir() error = nil, want non-nil")
		}
	})

	t.Run("valid path trims surrounding whitespace", func(t *testing.T) {
		t.Setenv("DATA_DIR", "  /var/lib/keben  ")

		dir, err := resolveDataDir()
		if err != nil {
			t.Fatalf("resolveDataDir() error = %v, want nil", err)
		}
		if dir != "/var/lib/keben" {
			t.Fatalf("resolveDataDir() = %q, want %q", dir, "/var/lib/keben")
		}
	})
}

func TestResolveListenAddr(t *testing.T) {
	t.Run("unset HOST defaults to loopback 127.0.0.1", func(t *testing.T) {
		t.Setenv("HOST", "placeholder")
		t.Setenv("PORT", "placeholder")
		if err := os.Unsetenv("HOST"); err != nil {
			t.Fatalf("Unsetenv(HOST) error = %v", err)
		}
		if err := os.Unsetenv("PORT"); err != nil {
			t.Fatalf("Unsetenv(PORT) error = %v", err)
		}
		if got := resolveListenAddr(); got != "127.0.0.1:8080" {
			t.Fatalf("resolveListenAddr() = %q, want %q", got, "127.0.0.1:8080")
		}
	})

	t.Run("empty HOST defaults to loopback 127.0.0.1", func(t *testing.T) {
		t.Setenv("HOST", "   ")
		t.Setenv("PORT", "9090")
		if got := resolveListenAddr(); got != "127.0.0.1:9090" {
			t.Fatalf("resolveListenAddr() = %q, want %q", got, "127.0.0.1:9090")
		}
	})

	t.Run("explicit wildcard HOST preserved", func(t *testing.T) {
		t.Setenv("HOST", "0.0.0.0")
		t.Setenv("PORT", "8080")
		if got := resolveListenAddr(); got != "0.0.0.0:8080" {
			t.Fatalf("resolveListenAddr() = %q, want %q", got, "0.0.0.0:8080")
		}
	})

	t.Run("explicit IPv6 wildcard HOST preserved", func(t *testing.T) {
		t.Setenv("HOST", "::")
		t.Setenv("PORT", "8443")
		if got := resolveListenAddr(); got != "[::]:8443" {
			t.Fatalf("resolveListenAddr() = %q, want %q", got, "[::]:8443")
		}
	})
}

func TestRunAdminCommandDataDir(t *testing.T) {
	t.Run("help succeeds even when DATA_DIR is empty", func(t *testing.T) {
		t.Setenv("DATA_DIR", "")

		if err := runAdminCommand([]string{"--help"}, io.Discard, io.Discard); err != nil {
			t.Fatalf("runAdminCommand(--help) error = %v, want nil", err)
		}
	})

	t.Run("non-help command reports explicit empty DATA_DIR error", func(t *testing.T) {
		t.Setenv("DATA_DIR", "")

		err := runAdminCommand([]string{"school", "create", "--name", "THPT Test"}, io.Discard, io.Discard)
		if err == nil {
			t.Fatal("runAdminCommand(school create) error = nil, want non-nil")
		}
		if !strings.Contains(err.Error(), "DATA_DIR must not be empty") {
			t.Fatalf("runAdminCommand(school create) error = %q, want DATA_DIR error", err.Error())
		}
	})

	t.Run("unknown command still reports unknown admin command even when DATA_DIR is empty", func(t *testing.T) {
		t.Setenv("DATA_DIR", "")

		err := runAdminCommand([]string{"unknown-subcmd"}, io.Discard, io.Discard)
		if err == nil {
			t.Fatal("runAdminCommand(unknown-subcmd) error = nil, want non-nil")
		}
		if !strings.Contains(err.Error(), "unknown admin command") {
			t.Fatalf("runAdminCommand(unknown-subcmd) error = %q, want unknown admin command", err.Error())
		}
	})
}

func TestResolveMaxConns(t *testing.T) {
	t.Run("unset defaults to defaultMaxConns without warning", func(t *testing.T) {
		t.Setenv("MAX_CONNS", "placeholder")
		if err := os.Unsetenv("MAX_CONNS"); err != nil {
			t.Fatalf("Unsetenv(MAX_CONNS) error = %v", err)
		}

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
		if got := resolveMaxConns(logger); got != defaultMaxConns {
			t.Fatalf("resolveMaxConns() = %d, want %d", got, defaultMaxConns)
		}
		if logBuf.Len() != 0 {
			t.Fatalf("expected no log output when unset, got %q", logBuf.String())
		}
	})

	t.Run("empty whitespace defaults without warning", func(t *testing.T) {
		t.Setenv("MAX_CONNS", "   ")

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
		if got := resolveMaxConns(logger); got != defaultMaxConns {
			t.Fatalf("resolveMaxConns() = %d, want %d", got, defaultMaxConns)
		}
		if logBuf.Len() != 0 {
			t.Fatalf("expected no log output when empty, got %q", logBuf.String())
		}
	})

	t.Run("valid positive integer trims whitespace", func(t *testing.T) {
		t.Setenv("MAX_CONNS", "  2500  ")

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
		if got := resolveMaxConns(logger); got != 2500 {
			t.Fatalf("resolveMaxConns() = %d, want 2500", got)
		}
		if logBuf.Len() != 0 {
			t.Fatalf("expected no log output for valid MAX_CONNS, got %q", logBuf.String())
		}
	})

	for _, invalid := range []string{"0", "-42", "abc"} {
		t.Run("invalid_"+invalid, func(t *testing.T) {
			t.Setenv("MAX_CONNS", invalid)

			var logBuf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
			if got := resolveMaxConns(logger); got != defaultMaxConns {
				t.Fatalf("resolveMaxConns(%q) = %d, want %d", invalid, got, defaultMaxConns)
			}
			if !strings.Contains(logBuf.String(), "invalid MAX_CONNS") {
				t.Fatalf("expected warning log for %q, got %q", invalid, logBuf.String())
			}
		})
	}
}

func TestLimitListener(t *testing.T) {
	t.Run("enforces cap and releases slot on close", func(t *testing.T) {
		rawListener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen() error = %v", err)
		}
		limited := newLimitListener(rawListener, 2)
		acceptedCh := make(chan net.Conn, 4)
		var acceptWG sync.WaitGroup
		acceptWG.Add(1)
		go func() {
			defer acceptWG.Done()
			for {
				conn, acceptErr := limited.Accept()
				if acceptErr != nil {
					return
				}
				acceptedCh <- conn
			}
		}()

		clientConns := make([]net.Conn, 0, 3)
		defer func() {
			_ = limited.Close()
			acceptWG.Wait()
			for _, clientConn := range clientConns {
				_ = clientConn.Close()
			}
			for {
				select {
				case serverConn := <-acceptedCh:
					_ = serverConn.Close()
				default:
					return
				}
			}
		}()

		for idx := 0; idx < 3; idx++ {
			clientConn, dialErr := net.DialTimeout("tcp", limited.Addr().String(), 2*time.Second)
			if dialErr != nil {
				t.Fatalf("DialTimeout(%d) error = %v", idx, dialErr)
			}
			clientConns = append(clientConns, clientConn)
		}

		var heldConns []net.Conn
		for idx := 0; idx < 2; idx++ {
			select {
			case serverConn := <-acceptedCh:
				heldConns = append(heldConns, serverConn)
			case <-time.After(2 * time.Second):
				t.Fatalf("timed out waiting for accepted connection %d", idx+1)
			}
		}

		select {
		case extraConn := <-acceptedCh:
			_ = extraConn.Close()
			t.Fatal("accepted 3rd connection while cap of 2 was occupied")
		case <-time.After(60 * time.Millisecond):
		}

		_ = heldConns[0].Close()

		select {
		case thirdConn := <-acceptedCh:
			_ = thirdConn.Close()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for 3rd connection after releasing a slot")
		}
		_ = heldConns[1].Close()
	})

	t.Run("idempotent double close does not release another connection slot", func(t *testing.T) {
		rawListener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen() error = %v", err)
		}
		limited := newLimitListener(rawListener, 1)
		acceptedCh := make(chan net.Conn, 4)
		var acceptWG sync.WaitGroup
		acceptWG.Add(1)
		go func() {
			defer acceptWG.Done()
			for {
				conn, acceptErr := limited.Accept()
				if acceptErr != nil {
					return
				}
				acceptedCh <- conn
			}
		}()

		clientConns := make([]net.Conn, 0, 3)
		defer func() {
			_ = limited.Close()
			acceptWG.Wait()
			for _, clientConn := range clientConns {
				_ = clientConn.Close()
			}
			for {
				select {
				case serverConn := <-acceptedCh:
					_ = serverConn.Close()
				default:
					return
				}
			}
		}()

		for idx := 0; idx < 3; idx++ {
			clientConn, dialErr := net.DialTimeout("tcp", limited.Addr().String(), 2*time.Second)
			if dialErr != nil {
				t.Fatalf("DialTimeout(%d) error = %v", idx, dialErr)
			}
			clientConns = append(clientConns, clientConn)
		}

		var firstConn net.Conn
		select {
		case firstConn = <-acceptedCh:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for first connection")
		}

		_ = firstConn.Close()
		_ = firstConn.Close()

		var secondConn net.Conn
		select {
		case secondConn = <-acceptedCh:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for second connection")
		}

		_ = firstConn.Close()

		select {
		case thirdConn := <-acceptedCh:
			_ = thirdConn.Close()
			t.Fatal("3rd connection accepted after extra close on 1st connection")
		case <-time.After(60 * time.Millisecond):
		}

		_ = secondConn.Close()

		select {
		case thirdConn := <-acceptedCh:
			_ = thirdConn.Close()
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for 3rd connection after closing 2nd connection")
		}
	})

	t.Run("listener close unblocks accept waiting at capacity", func(t *testing.T) {
		rawListener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen() error = %v", err)
		}
		limited := newLimitListener(rawListener, 1)

		clientConn, err := net.DialTimeout("tcp", limited.Addr().String(), 2*time.Second)
		if err != nil {
			_ = limited.Close()
			t.Fatalf("DialTimeout() error = %v", err)
		}
		defer clientConn.Close()

		heldConn, err := limited.Accept()
		if err != nil {
			_ = limited.Close()
			t.Fatalf("Accept(first) error = %v", err)
		}
		defer heldConn.Close()

		acceptErrCh := make(chan error, 1)
		go func() {
			_, acceptErr := limited.Accept()
			acceptErrCh <- acceptErr
		}()

		time.Sleep(25 * time.Millisecond)
		if err := limited.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		_ = limited.Close()

		select {
		case acceptErr := <-acceptErrCh:
			if !errors.Is(acceptErr, net.ErrClosed) {
				t.Fatalf("blocked Accept() error = %v, want net.ErrClosed", acceptErr)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("blocked Accept() did not unblock on listener Close()")
		}

		if _, afterCloseErr := limited.Accept(); !errors.Is(afterCloseErr, net.ErrClosed) {
			t.Fatalf("Accept() after Close() error = %v, want net.ErrClosed", afterCloseErr)
		}
	})
}

func TestCountActiveTrustedProxies(t *testing.T) {
	cases := []struct {
		name   string
		values []string
		set    bool
		want   int
	}{
		{name: "unset defaults to loopback IPv4 and IPv6", set: false, want: 2},
		{name: "empty disables forwarded headers", values: []string{""}, set: true, want: 0},
		{name: "none disables forwarded headers", values: []string{"none"}, set: true, want: 0},
		{name: "off disables forwarded headers", values: []string{"OFF"}, set: true, want: 0},
		{name: "valid addresses and CIDRs", values: []string{"10.0.0.0/8", " 172.16.0.1 "}, set: true, want: 2},
		{name: "invalid entry falls back to zero", values: []string{"10.0.0.0/8", "not-an-ip"}, set: true, want: 0},
		{name: "mixed none and address falls back to zero", values: []string{"none", "10.0.0.1"}, set: true, want: 0},
		{name: "short ipv4-mapped prefix rejected", values: []string{"::ffff:10.0.0.0/64"}, set: true, want: 0},
		{name: "valid ipv4-mapped prefix accepted", values: []string{"::ffff:10.0.0.0/104"}, set: true, want: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !tc.set {
				t.Setenv("TRUSTED_PROXIES", "placeholder")
				if err := os.Unsetenv("TRUSTED_PROXIES"); err != nil {
					t.Fatalf("Unsetenv(TRUSTED_PROXIES) error = %v", err)
				}
			}
			h := api.NewWithConfig(nil, nil, api.Config{
				TrustedProxies:    tc.values,
				TrustedProxiesSet: tc.set,
			})
			defer h.Close()
			if got := h.TrustedProxyCount(); got != tc.want {
				t.Fatalf("TrustedProxyCount(%v, %v) = %d, want %d", tc.values, tc.set, got, tc.want)
			}
		})
	}
}

func TestNewHTTPServerH2CAndLimitListenerNetConn(t *testing.T) {
	t.Parallel()

	h := api.New(nil, nil)
	defer h.Close()

	srv := newHTTPServer("127.0.0.1:0", h, nil)
	if srv.IdleTimeout != 90*time.Second {
		t.Fatalf("IdleTimeout = %v, want 90s", srv.IdleTimeout)
	}
	if srv.Protocols == nil || !srv.Protocols.HTTP1() || !srv.Protocols.UnencryptedHTTP2() {
		t.Fatalf("expected HTTP1 and UnencryptedHTTP2 enabled, got %+v", srv.Protocols)
	}
	if srv.HTTP2 == nil || srv.HTTP2.MaxConcurrentStreams != 1024 || srv.HTTP2.WriteByteTimeout != 10*time.Second {
		t.Fatalf("unexpected HTTP2 config: %+v", srv.HTTP2)
	}

	rawListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}
	limited := newLimitListener(rawListener, 8)
	defer limited.Close()

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- srv.Serve(limited)
	}()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-serveDone
	}()

	addr := "http://" + limited.Addr().String() + "/healthz"

	h2cProtocols := new(http.Protocols)
	h2cProtocols.SetUnencryptedHTTP2(true)
	h2cClient := &http.Client{
		Transport: &http.Transport{Protocols: h2cProtocols},
		Timeout:   3 * time.Second,
	}
	defer h2cClient.CloseIdleConnections()

	h2Resp, err := h2cClient.Get(addr)
	if err != nil {
		t.Fatalf("h2c GET /healthz error = %v", err)
	}
	h2Body, _ := io.ReadAll(h2Resp.Body)
	_ = h2Resp.Body.Close()
	if h2Resp.StatusCode != http.StatusOK || h2Resp.ProtoMajor != 2 {
		t.Fatalf("h2c response status=%d proto=%s, want 200 HTTP/2", h2Resp.StatusCode, h2Resp.Proto)
	}
	if string(h2Body) != "{\"status\":\"ok\"}\n" {
		t.Fatalf("h2c body = %q", string(h2Body))
	}

	h1Protocols := new(http.Protocols)
	h1Protocols.SetHTTP1(true)
	h1Client := &http.Client{
		Transport: &http.Transport{Protocols: h1Protocols},
		Timeout:   3 * time.Second,
	}
	defer h1Client.CloseIdleConnections()

	h1Resp, err := h1Client.Get(addr)
	if err != nil {
		t.Fatalf("http1 GET /healthz error = %v", err)
	}
	_ = h1Resp.Body.Close()
	if h1Resp.StatusCode != http.StatusOK || h1Resp.ProtoMajor != 1 {
		t.Fatalf("http1 response status=%d proto=%s, want 200 HTTP/1.1", h1Resp.StatusCode, h1Resp.Proto)
	}

	probeRaw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen(probe) error = %v", err)
	}
	probeLim := newLimitListener(probeRaw, 2)
	defer probeLim.Close()
	dialCh := make(chan net.Conn, 1)
	go func() {
		c, _ := net.DialTimeout("tcp", probeLim.Addr().String(), 2*time.Second)
		dialCh <- c
	}()
	accConn, err := probeLim.Accept()
	if err != nil {
		t.Fatalf("probe Accept error = %v", err)
	}
	defer accConn.Close()
	if clientConn := <-dialCh; clientConn != nil {
		defer clientConn.Close()
	}
	unwrapper, ok := accConn.(interface{ NetConn() net.Conn })
	if !ok || unwrapper.NetConn() == nil {
		t.Fatal("expected limitListenerConn to implement NetConn() returning underlying net.Conn")
	}
}
