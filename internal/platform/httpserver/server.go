package httpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

var (
	ErrOptions   = errors.New("invalid HTTP server options")
	ErrServe     = errors.New("HTTP server stopped unexpectedly")
	ErrDrain     = errors.New("HTTP graceful drain deadline exceeded")
	ErrUndrained = errors.New("HTTP handlers did not join; dependent resources must remain open until process exit")
)

type Options struct {
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	DrainTimeout      time.Duration
	ForceJoinTimeout  time.Duration
	OnDrain           func()
	ErrorLog          *log.Logger
	TLSConfig         *tls.Config
	MaxConnections    int
}

type requests struct {
	mu        sync.Mutex
	accepting bool
	wg        sync.WaitGroup
	handler   http.Handler
}

func (r *requests) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	r.mu.Lock()
	if !r.accepting {
		r.mu.Unlock()
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}

	r.wg.Add(1)
	r.mu.Unlock()
	defer r.wg.Done()

	r.handler.ServeHTTP(w, request)
}

func (r *requests) stop() {
	r.mu.Lock()
	r.accepting = false
	r.mu.Unlock()
}

func Serve(ctx context.Context, listener net.Listener, handler http.Handler, options Options) error {
	if listener == nil {
		return ErrOptions
	}
	defer listener.Close()

	if handler == nil || options.OnDrain == nil || options.ErrorLog == nil {
		return ErrOptions
	}
	if options.MaxConnections < 0 || options.MaxConnections > 1024 ||
		(options.TLSConfig != nil && (options.TLSConfig.MinVersion < tls.VersionTLS12 || len(options.TLSConfig.Certificates) == 0)) {
		return ErrOptions
	}

	for _, v := range []time.Duration{
		options.ReadHeaderTimeout,
		options.WriteTimeout,
		options.IdleTimeout,
		options.DrainTimeout,
		options.ForceJoinTimeout,
	} {
		if v <= 0 {
			return ErrOptions
		}
	}

	tracked := &requests{accepting: true, handler: handler}
	if options.MaxConnections > 0 {
		listener = &limitedListener{Listener: listener, slots: make(chan struct{}, options.MaxConnections)}
	}
	if options.TLSConfig != nil {
		listener = tls.NewListener(listener, options.TLSConfig.Clone())
	}
	server := &http.Server{
		Handler:           tracked,
		ReadHeaderTimeout: options.ReadHeaderTimeout,
		WriteTimeout:      options.WriteTimeout,
		IdleTimeout:       options.IdleTimeout,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          options.ErrorLog,
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	var serveErr error

	select {
	case serveErr = <-served:
		tracked.stop()
		options.OnDrain()
		_ = server.Close()
	case <-ctx.Done():
		tracked.stop()
		options.OnDrain()
		grace, cancel := context.WithTimeout(context.Background(), options.DrainTimeout)
		shutdownErr := server.Shutdown(grace)
		cancel()
		if shutdownErr != nil {
			_ = server.Close()
			serveErr = ErrDrain
		}

		result := <-served
		if serveErr == nil && !errors.Is(result, http.ErrServerClosed) {
			serveErr = ErrServe
		}
	}
	// Admission is closed before Wait, so Add cannot race with a zero-count Wait.
	joined := make(chan struct{})
	go func() {
		tracked.wg.Wait()
		close(joined)
	}()
	timer := time.NewTimer(options.ForceJoinTimeout)
	defer timer.Stop()

	select {
	case <-joined:
	case <-timer.C:
		return errors.Join(ErrUndrained, serveErr)
	}

	if serveErr != nil {
		if errors.Is(serveErr, ErrDrain) {
			return ErrDrain
		}

		return ErrServe
	}

	return nil
}
