package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/jkaninda/logger"
	"github.com/redis/go-redis/v9"
)

const (
	workerBeatEvery = 10 * time.Second
	workerBeatStale = 30 * time.Second
)

// The worker has no HTTP port, so the image's HEALTHCHECK reads this file's age instead.
var workerHeartbeat = filepath.Join(os.TempDir(), "guestbook-worker.alive")

type moderator struct {
	store  *Store
	rdb    *redis.Client
	words  []string
	review string
}

func runWorker(cfg Config) error {
	if cfg.RedisURL == "" {
		return errors.New("the worker needs REDIS_URL: it hears about new entries from the web replicas over Redis")
	}
	if len(cfg.BlockedWords) == 0 {
		return errors.New("BLOCKED_WORDS is empty, so there is nothing to moderate")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := openStore(cfg, cfg.AutoMigrate)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return err
	}
	m := &moderator{store: store, rdb: redis.NewClient(opts), words: cfg.BlockedWords}
	defer func() { _ = m.rdb.Close() }()
	if cfg.GuestbookURL != "" {
		m.review = cfg.GuestbookURL + "/admin"
	}

	go beat(ctx)
	ps := m.rdb.Subscribe(ctx, eventsChannel)
	defer func() { _ = ps.Close() }()
	if _, err := ps.Receive(ctx); err != nil {
		return fmt.Errorf("subscribe to Redis: %w", err)
	}
	logger.Info("moderation worker started", "blocked_words", len(m.words),
		"guestbook", orDash(cfg.GuestbookURL), "release", cfg.Miabi["MIABI_RELEASE"])

	m.backlog(ctx)
	for {
		select {
		case <-ctx.Done():
			logger.Info("moderation worker stopped")
			_ = os.Remove(workerHeartbeat)
			return nil
		case msg := <-ps.Channel():
			var ev Event
			if json.Unmarshal([]byte(msg.Payload), &ev) == nil && ev.Type == "created" && ev.Entry != nil {
				m.moderate(ctx, *ev.Entry)
			}
		}
	}
}

// backlog checks entries signed while the worker was down.
func (m *moderator) backlog(ctx context.Context) {
	entries, _, err := m.store.AdminList(ctx, EntryFilter{Status: "visible", Limit: 200})
	if err != nil {
		logger.Warn("backlog scan failed", "error", err)
		return
	}
	for _, e := range entries {
		m.moderate(ctx, e)
	}
}

func (m *moderator) moderate(ctx context.Context, e Entry) {
	word := blockedWord(e.Name+" "+e.Message, m.words)
	if word == "" || e.Hidden {
		return
	}
	hidden := true
	entry, err := m.store.SetFlags(ctx, uint64(e.ID), nil, &hidden)
	if err != nil {
		logger.Error("could not hide entry", "id", e.ID, "error", err)
		return
	}
	if err := publishTo(ctx, m.rdb, Event{Type: "updated", Entry: &entry}); err != nil {
		logger.Warn("could not push the change to open walls", "id", e.ID, "error", err)
	}
	logger.Warn("entry hidden", "id", e.ID, "name", e.Name, "word", word, "review", orDash(m.review))
}

// blockedWord matches whole words, case-insensitively, so "scampi" does not trip "scam".
func blockedWord(text string, words []string) string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, f := range fields {
		for _, w := range words {
			if f == w {
				return w
			}
		}
	}
	return ""
}

func beat(ctx context.Context) {
	t := time.NewTicker(workerBeatEvery)
	defer t.Stop()
	for {
		now := time.Now()
		if err := os.WriteFile(workerHeartbeat, []byte(now.Format(time.RFC3339)), 0o644); err != nil {
			logger.Warn("heartbeat write failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func workerHeartbeatAge() (time.Duration, bool) {
	info, err := os.Stat(workerHeartbeat)
	if err != nil {
		return 0, false
	}
	return time.Since(info.ModTime()), true
}

func checkWorkerHeartbeat(age time.Duration) error {
	if age > workerBeatStale {
		return fmt.Errorf("worker heartbeat is %s old", age.Round(time.Second))
	}
	return nil
}
