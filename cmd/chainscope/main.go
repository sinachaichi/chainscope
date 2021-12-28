// Command chainscope runs the services and maintenance tasks.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"syscall"

	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/config"
	"github.com/sinachaichi/chainscope/internal/metric"
	"github.com/sinachaichi/chainscope/internal/store"
	"github.com/sinachaichi/chainscope/internal/telemetry"
)

// app is what every command can use.
type app struct {
	cfg   config.Config
	log   *zap.Logger
	store *store.Store
}

type command struct {
	help string
	run  func(ctx context.Context, a *app, args []string) error
}

var commands = map[string]command{
	"serve":    {"run the HTTP and WebSocket API", serve},
	"sync":     {"follow the chain and build the series", syncChain},
	"relay":    {"send live node events to Redis", relay},
	"migrate":  {"create or update the database schema", migrate},
	"baseline": {"start from a known block instead of genesis", baseline},
	"backfill": {"load history from the Glassnode API", backfill},
	"import":   {"load history from a Glassnode CSV file", importCSV},
	"tags":     {"replace the tagged wallets from a CSV file", tags},
	"key":      {"create or revoke an API key", key},
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		cancel()
		<-stop
		os.Exit(1) // second signal, do not wait
	}()
	err := run(ctx, os.Args[1:])
	if err != nil && !errors.Is(err, flag.ErrHelp) && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "chainscope:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		usage()
		return errors.New("no command given")
	}
	cmd, ok := commands[args[0]]
	if !ok {
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log, err := telemetry.NewLogger(cfg.LogLevel)
	if err != nil {
		return err
	}
	defer func() { _ = log.Sync() }()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	return cmd.run(ctx, &app{cfg: cfg, log: log, store: st}, args[1:])
}

func assetFlag(fs *flag.FlagSet) *string {
	return fs.String("asset", string(metric.Bitcoin), "btc or eth")
}

// parseAsset reads the flags of a command that only has -asset.
func (a *app) parseAsset(name string, args []string) (metric.Asset, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	coin := assetFlag(fs)
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	return metric.ParseAsset(*coin)
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: chainscope <command> [flags]")
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(os.Stderr, "  %-10s %s\n", n, commands[n].help)
	}
}
