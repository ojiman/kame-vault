package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/ojiman/kame-vault/internal/web"
)

const noCheckDate = "kv serve needs check.from in kv.json: the day from which you want to check your spending, for example " +
	`"check": {"from": "2026-12-25"}`

// serve shows the page until it is stopped. It prints its address and nothing else.
func serve(args []string, env Env) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // Run prints the error
	addr := flags.String("addr", "127.0.0.1:8080", "")
	if err := flags.Parse(args); err != nil {
		return errUsage{err}
	}
	if flags.NArg() > 0 {
		return errUsage{errors.New("kv serve takes only --addr")}
	}
	cfg, s, err := openWithSettings(env)
	if err != nil {
		return err
	}
	defer s.Close()
	if !cfg.HasCheckDate() {
		return errPublic{errors.New(noCheckDate)}
	}
	l, err := listen(*addr)
	if err != nil {
		return err
	}
	defer l.Close()
	at := l.Addr().String()
	site, err := web.New(s, web.Options{Addr: at, Now: time.Now, Settings: cfg.CheckCurrent})
	if err != nil {
		return err
	}

	ctx := env.Context
	if ctx == nil {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
	}
	server := &http.Server{
		Handler:           site,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0), // it could have parts of a request
	}
	ended := make(chan error, 1)
	go func() { ended <- server.Serve(l) }()
	fmt.Fprintf(env.Stdout, "http://%s\n", at)
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
		wait, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(wait)
	}
}

// listen takes only addresses that no other computer can reach: the page has no HTTPS of
// its own (design §10.3).
func listen(addr string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if host == "localhost" {
		host = "127.0.0.1" // whatever the computer says that the name means
	}
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return nil, errPublic{errors.New("kv serve works only on this computer: --addr is 127.0.0.1 and a port, for example 127.0.0.1:8080")}
	}
	l, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil, errPublic{fmt.Errorf("cannot use this address; is kv serve already running, for example? %w", err)}
	}
	return l, nil
}

func webKey(reset bool, env Env) error {
	if err := errors.Join(needsPerson(env), needsDataDir(env)); err != nil {
		return err
	}
	get := web.Key
	if reset {
		get = web.ResetKey
	}
	key, err := get(env.DataDir)
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, key)
	return nil
}
