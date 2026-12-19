// Command redpen is the CLI entrypoint for the Redpen code review server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"redpen/internal/api"
	"redpen/internal/config"
	"redpen/internal/db"
	"redpen/internal/events"
	"redpen/internal/jj"
	"redpen/internal/mcpserver"
	"redpen/web"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "redpen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage(os.Stdout)
		return nil
	}

	switch args[0] {
	case "serve":
		return runServe(args[1:])
	case "mcp":
		return runMCP(args[1:])
	case "help", "-h", "--help":
		printUsage(os.Stdout)
		return nil
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		printUsage(os.Stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func printUsage(w *os.File) {
	fmt.Fprint(w, `Usage: redpen <command> [flags]

Commands:
  serve   Start the Redpen HTTP server
  mcp     Run the stdio MCP server

Run "redpen <command> -h" for command-specific flags.
`)
}

func runServe(args []string) error {
	cfg, err := config.Load(args)
	if err != nil {
		return err
	}

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()

	jjClient := jj.NewClient(cfg.JJBin)
	broker := events.NewBroker()
	mcpSrv := mcpserver.New(store, broker)
	srv := api.NewServer(store, jjClient, broker)
	srv.SetMCPHandler(mcpSrv.HTTPHandler())

	staticFS, err := web.DistFS()
	if err != nil {
		return fmt.Errorf("load embedded frontend: %w", err)
	}
	srv.SetStaticFS(staticFS)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	}
	log.Printf("redpen listening on http://%s", listener.Addr().String())
	log.Printf("database: %s", cfg.DBPath)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- httpServer.Serve(listener)
	}()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	log.Printf("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown server: %w", err)
	}
	return nil
}

func runMCP(args []string) error {
	cfg, err := config.Load(args)
	if err != nil {
		return err
	}

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer store.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The stdio transport runs in a separate process from `redpen serve`, so
	// there are no browser SSE subscribers to notify.
	srv := mcpserver.New(store, nil)
	if err := srv.RunStdio(ctx); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("run stdio MCP server: %w", err)
	}
	return nil
}
