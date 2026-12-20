package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/jkaninda/okapi/okapicli"
	"github.com/redis/go-redis/v9"
)

// The commands in this file are made to be run from a shell in the container, e.g. Miabi's console Shell.

func runStats(cfg Config) error {
	ctx := context.Background()
	store, err := openStore(cfg, cfg.AutoMigrate)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	st, err := store.Stats(ctx, 7)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	host, _ := os.Hostname()
	p := cfg.Miabi.Placement()
	row := func(k string, v any) { _, _ = fmt.Fprintf(w, "%s\t%v\n", k, v) }
	row("app", cfg.AppName+" "+cfg.Version)
	row("host", host)
	if p.Release != "" {
		row("release", p.Release)
		row("node", p.Node)
		row("replica", orDash(p.Slot))
	}
	row("database", dbDisplayName(cfg.DBDriver))
	row("redis", redisStatus(ctx, cfg.RedisURL))
	row("entries", fmt.Sprintf("%d (%d visible, %d hidden, %d pinned)", st.Total, st.Visible, st.Hidden, st.Pinned))
	row("today", st.Today)
	row("reactions", st.Reactions)
	row("visitors", st.Visitors)
	return w.Flush()
}

func runEntries(cmd *okapicli.Command, cfg Config) error {
	ctx := context.Background()
	store, err := openStore(cfg, cfg.AutoMigrate)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	status := cmd.GetString("status")
	switch status {
	case "", "visible", "hidden", "pinned":
	default:
		return fmt.Errorf("--status must be visible, hidden or pinned, not %q", status)
	}
	entries, total, err := store.AdminList(ctx, EntryFilter{Status: status, Query: cmd.GetString("query"), Limit: cmd.GetInt("limit")})
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tWHEN\tFLAGS\tNAME\tMESSAGE")
	for _, e := range entries {
		_, _ = fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", e.ID, e.CreatedAt.Format("2006-01-02 15:04"),
			entryFlags(e), clip(e.Name, 20), clip(e.Message, 60))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Printf("%d of %d entries\n", len(entries), total)
	return nil
}

func runSetHidden(cmd *okapicli.Command, cfg Config, hidden bool) error {
	ids, err := parseIDs(cmd.Args())
	if err != nil {
		return err
	}
	ctx := context.Background()
	store, err := openStore(cfg, cfg.AutoMigrate)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	verb := map[bool]string{true: "hidden", false: "back on the wall"}[hidden]
	for _, id := range ids {
		entry, err := store.SetFlags(ctx, id, nil, &hidden)
		if err != nil {
			return fmt.Errorf("entry %d: %w", id, err)
		}
		fmt.Printf("entry %d %s: %s\n", id, verb, clip(entry.Message, 60))
		if err := publishEvent(ctx, cfg.RedisURL, Event{Type: "updated", Entry: &entry}); err != nil {
			fmt.Printf("  open walls refresh on reload (%v)\n", err)
		}
	}
	return nil
}

var errNoRedis = errors.New("no REDIS_URL, so this change is not pushed live")

// publishEvent sends ev to every replica's live clients; it needs Redis, since a CLI shares no memory with the server.
func publishEvent(ctx context.Context, url string, ev Event) error {
	if url == "" {
		return errNoRedis
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return err
	}
	rdb := redis.NewClient(opts)
	defer func() { _ = rdb.Close() }()
	return publishTo(ctx, rdb, ev)
}

func publishTo(ctx context.Context, rdb *redis.Client, ev Event) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return rdb.Publish(ctx, eventsChannel, payload).Err()
}

func redisStatus(ctx context.Context, url string) string {
	if url == "" {
		return "not configured (in-process broker)"
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return "invalid REDIS_URL"
	}
	rdb := redis.NewClient(opts)
	defer func() { _ = rdb.Close() }()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return "down: " + err.Error()
	}
	return "up"
}

func sweepPhotos(ctx context.Context, cfg Config, store *Store, minAge time.Duration, dryRun bool) (int, error) {
	if _, err := os.Stat(cfg.UploadsDir); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	uploads, err := NewUploads(cfg.UploadsDir, cfg.MaxUploadMB)
	if err != nil {
		return 0, err
	}
	return uploads.Sweep(ctx, store, minAge, dryRun)
}

func parseIDs(args []string) ([]uint64, error) {
	if len(args) == 0 {
		return nil, errors.New("give at least one entry id, e.g. `guestbook hide 42` (see `guestbook entries`)")
	}
	ids := make([]uint64, 0, len(args))
	for _, a := range args {
		id, err := strconv.ParseUint(a, 10, 64)
		if err != nil || id == 0 {
			return nil, fmt.Errorf("%q is not an entry id", a)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func entryFlags(e Entry) string {
	var f []string
	if e.Pinned {
		f = append(f, "pinned")
	}
	if e.Hidden {
		f = append(f, "hidden")
	}
	if e.Photo != "" {
		f = append(f, "photo")
	}
	return orDash(strings.Join(f, ","))
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
