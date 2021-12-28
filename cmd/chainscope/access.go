package main

import (
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"go.uber.org/zap"

	"github.com/sinachaichi/chainscope/internal/metric"
)

func tags(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("tags", flag.ContinueOnError)
	path := fs.String("file", "", "CSV file with address,tag and a header")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := os.Open(*path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	list := map[string]string{}
	for line := 1; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if line == 1 {
			continue
		}
		if len(rec) < 2 {
			return fmt.Errorf("line %d: need address and tag", line)
		}
		list[metric.CanonicalAddress(strings.TrimSpace(rec[0]))] = strings.TrimSpace(rec[1])
	}
	if len(list) == 0 {
		return errors.New("the file has no wallets, nothing was changed")
	}
	if err := a.store.ReplaceTags(ctx, list); err != nil {
		return err
	}
	a.log.Info("wallet tags replaced", zap.Int("count", len(list)))
	return nil
}

func key(ctx context.Context, a *app, args []string) error {
	fs := flag.NewFlagSet("key", flag.ContinueOnError)
	name := fs.String("name", "", "who uses the key")
	revoke := fs.Bool("revoke", false, "revoke the keys with this name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *name == "" {
		return errors.New("-name is required")
	}
	if *revoke {
		n, err := a.store.RevokeKeys(ctx, *name)
		if err == nil {
			fmt.Printf("revoked %d\n", n)
		}
		return err
	}
	k, err := a.store.CreateKey(ctx, *name)
	if err == nil {
		fmt.Println(k) // shown only once
	}
	return err
}
