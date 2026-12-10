package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/andrgw/nightly/internal/room"
)

// renderProxies is how many proxies Render puts in front of a service, each
// adding to X-Forwarded-For: Cloudflare, Render's load balancer and its
// internal router (measured with /whoami).
const renderProxies = 3

// serve runs a room server until interrupted. It listens on --addr, or on
// $PORT the way most hosting services expect, or on :8080.
func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "", "address to listen on (default :$PORT, or :8080)")
	proxies := fs.Int("proxies", 0, "how many reverse proxies are in front, each adding to X-Forwarded-For (GET /whoami shows the address used)")
	debug := fs.Bool("debug", false, "show the X-Forwarded-For chain at /whoami, to help set --proxies")
	fs.Parse(args)
	// Render sets $RENDER and always runs services behind its proxies.
	if *proxies == 0 && os.Getenv("RENDER") != "" {
		*proxies = renderProxies
	}
	if *addr == "" {
		*addr = ":8080"
		if p := os.Getenv("PORT"); p != "" {
			*addr = ":" + p
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	rooms := room.NewServer(room.ServerOptions{ProxyHops: *proxies, Debug: *debug})
	go rooms.Run(ctx)
	hs := &http.Server{
		Addr:              *addr,
		Handler:           rooms.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
		// No WriteTimeout: room streams stay open. They end when the
		// server shuts down.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(shut)
	}()
	log.Printf("nightly rooms listening on %s", *addr)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped // let open requests finish
	return nil
}
