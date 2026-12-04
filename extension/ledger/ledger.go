// Package ledger is a sqlite-backed extension recording gains, failures and
// original payloads, so optimizations stay reversible and bad ones are learned.
package ledger

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/gascoigne-ai/gascoigne-cli/component"
	"github.com/gascoigne-ai/gascoigne-cli/payload"
)

// ErrNotFound is returned when a raw id has no stored original, for instance
// because it outlived RawTTL.
var ErrNotFound = errors.New("not found")

// Ledger is the sqlite-backed implementation of component.Ledger.
type Ledger struct {
	cfg  *Config
	db   *gorm.DB
	path string
	now  func() time.Time // a field so tests can move the clock
}

// Path is the database file in use, after the env override and defaults.
func (l *Ledger) Path() string { return l.path }

var _ component.Ledger = (*Ledger)(nil)

// New returns a ledger that is not started yet; Start opens its database.
func New(cfg *Config) *Ledger {
	return &Ledger{cfg: cfg, now: time.Now}
}

// Start opens the database and creates or migrates its schema.
func (l *Ledger) Start(ctx context.Context, _ component.Host) error {
	path, err := l.cfg.File()
	if err != nil {
		return err
	}
	l.path = path
	if InMemory(path) {
		l.db, err = openMemory()
	} else {
		l.db, err = openFile(path)
	}
	if err != nil {
		return err
	}
	if err := l.db.WithContext(ctx).AutoMigrate(&event{}, &step{}, &raw{}, &failure{}, &usage{}, &toolStat{}, &dailyStat{}, &dailyStepStat{}); err != nil {
		return fmt.Errorf("ledger migrate: %w", err)
	}
	if err := l.migrateKeys(ctx); err != nil {
		return fmt.Errorf("ledger migrate keys: %w", err)
	}
	if err := l.migrateRerequested(ctx); err != nil {
		return fmt.Errorf("ledger migrate rerequested: %w", err)
	}
	if err := l.pruneToolStats(ctx); err != nil {
		return err
	}
	if err := l.pruneEvents(ctx); err != nil {
		return err
	}
	if err := l.pruneRollup(ctx); err != nil {
		return err
	}
	return l.prune(ctx)
}

// openFile opens the sqlite file at path, creating it private to the user.
func openFile(path string) (*gorm.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Originals of tool output live here; sqlite would create the file 0644.
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	}
	dsn := "file:" + url.PathEscape(path) + "?_pragma=journal_mode(wal)&_pragma=busy_timeout(5000)"
	return gorm.Open(gormlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
}

// openMemory opens a private in-memory database. Every connection to
// ":memory:" is a database of its own, so the pool is held to one connection
// that never expires.
func openMemory() (*gorm.DB, error) {
	db, err := gorm.Open(gormlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	pool.SetConnMaxLifetime(0)
	pool.SetConnMaxIdleTime(0)
	return db, nil
}

// Shutdown closes the database.
func (l *Ledger) Shutdown(context.Context) error {
	if l.db == nil {
		return nil
	}
	db, err := l.db.DB()
	if err != nil {
		return err
	}
	return db.Close()
}

func (l *Ledger) prune(ctx context.Context) error {
	if l.cfg.RawTTL == 0 {
		return nil
	}
	cutoff := l.now().Add(-l.cfg.RawTTL).UnixMilli()
	return l.db.WithContext(ctx).Where("created < ?", cutoff).Delete(&raw{}).Error
}

// pruneEvents drops runs, their steps, API usage and failure history older
// than EventsTTL; 0 keeps them all. The runs and steps are first added to the
// daily rollups, in the same transaction, so their totals outlive them.
func (l *Ledger) pruneEvents(ctx context.Context) error {
	if l.cfg.EventsTTL == 0 {
		return nil
	}
	cutoff := l.now().Add(-l.cfg.EventsTTL).UnixMilli()
	return l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := rollUp(tx, cutoff); err != nil {
			return err
		}
		old := tx.Model(&event{}).Select("id").Where("ts < ?", cutoff)
		if err := tx.Where("event_id IN (?)", old).Delete(&step{}).Error; err != nil {
			return err
		}
		if err := tx.Where("ts < ?", cutoff).Delete(&event{}).Error; err != nil {
			return err
		}
		if err := tx.Where("ts < ?", cutoff).Delete(&usage{}).Error; err != nil {
			return err
		}
		return tx.Where("last_ts < ?", cutoff).Delete(&failure{}).Error
	})
}

// SaveRaw stores p and returns a content-derived id; saving again refreshes its TTL.
// idLengths are the hex lengths a raw id tries, shortest first: every hint
// carries one, and 8 hex digits cost ~7 fewer tokens than 16. A prefix
// already holding another original moves on to a longer one, so ids stay
// unique and content-addressed: the same text gets the same id, whatever
// its attrs (session, agent), so an output seen twice is stored once.
var idLengths = []int{8, 12, 16, 64}

func (l *Ledger) SaveRaw(ctx context.Context, key string, content *payload.Payload) (string, error) {
	blob, err := json.Marshal(content)
	if err != nil {
		return "", err
	}
	full := sha256.Sum256([]byte(content.Text()))
	sum := hex.EncodeToString(full[:])
	packed, err := pack(blob)
	if err != nil {
		return "", err
	}
	db := l.db.WithContext(ctx)
	for _, n := range idLengths {
		id := sum[:n]
		taken, same, err := l.holds(ctx, id, content.Text())
		if err != nil {
			return "", err
		}
		if !taken {
			// Another process may insert the same id in between: then the
			// row decides, as if it had been there.
			err := db.Create(&raw{ID: id, Created: time.Now().UnixMilli(), Key: storedKey(key), Payload: packed}).Error
			if err == nil {
				return id, l.evictRaw(ctx, id)
			}
			var herr error
			if _, same, herr = l.holds(ctx, id, content.Text()); herr != nil {
				return "", fmt.Errorf("raw %s: check after failed insert (%v): %w", id, err, herr)
			}
			if !same {
				continue
			}
		}
		if same {
			return id, db.Model(&raw{}).Where("id = ?", id).Update("created", time.Now().UnixMilli()).Error
		}
	}
	return "", fmt.Errorf("raw: no free id for %s", sum)
}

// holds reports whether id is taken and whether by the same text.
func (l *Ledger) holds(ctx context.Context, id, text string) (taken, same bool, err error) {
	var r raw
	err = l.db.WithContext(ctx).Select("payload").Take(&r, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	blob, err := unpack(r.Payload)
	if err != nil {
		return true, false, nil
	}
	var old payload.Payload
	return true, json.Unmarshal(blob, &old) == nil && old.Text() == text, nil
}

// GetRaw returns the original saved under id and the key it was saved for. It
// wraps ErrNotFound when the id is unknown.
func (l *Ledger) GetRaw(ctx context.Context, id string) (string, *payload.Payload, error) {
	var r raw
	err := l.db.WithContext(ctx).Take(&r, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil, fmt.Errorf("raw %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return "", nil, err
	}
	blob, err := unpack(r.Payload)
	if err != nil {
		return "", nil, fmt.Errorf("raw %s: %w", id, err)
	}
	var p payload.Payload
	return r.Key, &p, json.Unmarshal(blob, &p)
}

// pack gzips an original: command output compresses several times over.
func pack(blob []byte) ([]byte, error) {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(blob); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// unpack reverses pack. Rows saved before compression are plain JSON,
// which never starts with the gzip magic.
func unpack(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		return data, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

// RawUsage is what stored originals take up.
type RawUsage struct {
	Count int64 `json:"count"`
	Bytes int64 `json:"bytes"` // compressed, as stored
}

// RawUsage counts stored originals and their size.
func (l *Ledger) RawUsage(ctx context.Context) (RawUsage, error) {
	var u RawUsage
	err := l.db.WithContext(ctx).Model(&raw{}).Select("count(*) AS count, coalesce(sum(length(payload)), 0) AS bytes").Scan(&u).Error
	return u, err
}

// FlushRaw deletes stored originals saved before cutoff (zero: all) and
// gives the space back to the disk. Their hints stop resolving.
func (l *Ledger) FlushRaw(ctx context.Context, cutoff time.Time) (int64, error) {
	q := l.db.WithContext(ctx).Where("1 = 1")
	if !cutoff.IsZero() {
		q = q.Where("created < ?", cutoff.UnixMilli())
	}
	res := q.Delete(&raw{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, l.db.WithContext(ctx).Exec("VACUUM").Error
}

// Record stores the event of one pipeline run for the stats, and the optimized
// output when the event carries one.
func (l *Ledger) Record(ctx context.Context, ev component.Event) error {
	if ev.RawID != "" && ev.Output != "" {
		if err := l.saveOutput(ctx, ev.RawID, ev.Output); err != nil {
			return err
		}
	}
	steps := make([]step, len(ev.Steps))
	for i, s := range ev.Steps {
		steps[i] = step{Optimizer: s.Optimizer, Family: s.Family, Dialect: s.Dialect, RawTokens: s.RawTokens, OutTokens: s.OutTokens}
	}
	db := l.db.WithContext(ctx)
	if isRawRerun(ev) { // the agent was not content with an earlier optimized result
		if err := markRerequested(db, storedKey(ev.Key), ev.TS.UnixMilli(), &ev.Session); err != nil {
			return err
		}
	}
	var runMS *int64
	if ev.Run != nil {
		ms := ev.Run.Milliseconds()
		runMS = &ms
	}
	if err := db.Create(&event{
		TS:         ev.TS.UnixMilli(),
		Session:    ev.Session,
		Agent:      ev.Agent,
		Model:      ev.Model,
		Command:    ev.Command,
		Filter:     ev.Filter,
		Reason:     ev.Reason,
		Type:       ev.Type,
		ExitCode:   ev.ExitCode,
		RunMS:      runMS,
		Cwd:        ev.Cwd,
		Pipeline:   ev.Pipeline,
		Key:        storedKey(ev.Key),
		Route:      ev.Route,
		Optimizers: strings.Join(ev.Optimizers, ","),
		RawTokens:  ev.RawTokens,
		OutTokens:  ev.OutTokens,
		DurationMS: ev.Duration.Milliseconds(),
		RawID:      ev.RawID,
		Outcome:    string(ev.Outcome),
		Steps:      steps,
	}).Error; err != nil {
		return err
	}
	if ev.Outcome == component.Optimized && ev.Key != "" && l.cfg.RecoverAfter > 0 {
		return l.recover(db, storedKey(ev.Key))
	}
	return nil
}

// recover counts an optimized run of key toward forgiving a failure: every
// RecoverAfter of them, with no new failure between, drop the count by one.
func (l *Ledger) recover(db *gorm.DB, key string) error {
	if err := db.Model(&failure{}).Where("key = ?", key).Update("ok", gorm.Expr("ok + 1")).Error; err != nil {
		return err
	}
	if err := db.Model(&failure{}).Where("key = ? AND ok >= ?", key, l.cfg.RecoverAfter).
		Updates(map[string]any{"count": gorm.Expr("count - 1"), "ok": 0}).Error; err != nil {
		return err
	}
	return db.Delete(&failure{}, "key = ? AND count <= 0", key).Error
}

// MarkFailure counts one more failure for key. The history filter reads the count
// back with Failures.
func (l *Ledger) MarkFailure(ctx context.Context, key string, reason component.FailureReason) error {
	f := failure{Key: storedKey(key), Count: 1, LastTS: time.Now().UnixMilli(), Reason: string(reason)}
	if reason == component.ReasonRawRequested {
		if err := markRerequested(l.db.WithContext(ctx), f.Key, f.LastTS, nil); err != nil {
			return err
		}
	}
	return l.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "key"}},
		DoUpdates: clause.Assignments(map[string]any{
			"count":   gorm.Expr("count + 1"),
			"ok":      0,
			"last_ts": f.LastTS,
			"reason":  f.Reason,
		}),
	}).Create(&f).Error
}

// Failures reports how often key failed; the count is zero when it never did.
func (l *Ledger) Failures(ctx context.Context, key string) (component.FailureInfo, error) {
	var f failure
	err := l.db.WithContext(ctx).Take(&f, "key = ?", storedKey(key)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return component.FailureInfo{}, nil
	}
	return component.FailureInfo{Count: f.Count, Reason: component.FailureReason(f.Reason), Last: time.UnixMilli(f.LastTS)}, err
}

// Forget clears failure history for key, re-enabling optimization.
func (l *Ledger) Forget(ctx context.Context, key string) error {
	return l.db.WithContext(ctx).Delete(&failure{Key: storedKey(key)}).Error
}

// saveOutput keeps the first output shown for original id. The same original
// is one row, and a later run of it can be folded by rerun against this very
// output, so overwriting it would leave only a pointer to compare with.
func (l *Ledger) saveOutput(ctx context.Context, id, text string) error {
	packed, err := pack([]byte(text))
	if err != nil {
		return err
	}
	return l.db.WithContext(ctx).Model(&raw{}).Where("id = ? AND (output IS NULL OR length(output) = 0)", id).Update("output", packed).Error
}

// RecentOutputs returns outputs of the latest optimized runs of key in
// session since the given time, newest first (component.OutputHistory).
func (l *Ledger) RecentOutputs(ctx context.Context, session, key string, since time.Time, limit int) ([]string, error) {
	var ids []string
	err := l.db.WithContext(ctx).Model(&event{}).
		Where("session = ? AND key = ? AND raw_id != '' AND ts >= ?", session, storedKey(key), since.UnixMilli()).
		Order("ts DESC, id DESC").Limit(limit).Pluck("raw_id", &ids).Error
	if err != nil {
		return nil, err
	}
	var outs []string
	for _, id := range ids {
		out, ok, err := l.GetOutput(ctx, id)
		if err != nil {
			return nil, err
		}
		if ok {
			outs = append(outs, out)
		}
	}
	return outs, nil
}

// GetOutput returns the optimized text first produced from original id;
// false when none was kept (runs from before outputs were kept, or pruned).
func (l *Ledger) GetOutput(ctx context.Context, id string) (string, bool, error) {
	var r raw
	err := l.db.WithContext(ctx).Select("output").Where("id = ?", id).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && len(r.Output) == 0 {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	out, err := unpack(r.Output)
	if err != nil {
		return "", false, err
	}
	return string(out), true, nil
}

// evictRaw keeps an in-memory ledger's originals under the cap, dropping the
// oldest first but never keep, the one just saved. A file ledger is bounded by
// RawTTL instead.
func (l *Ledger) evictRaw(ctx context.Context, keep string) error {
	if !InMemory(l.path) {
		return nil
	}
	limit := l.cfg.memoryCap()
	db := l.db.WithContext(ctx)
	for {
		usage, err := l.RawUsage(ctx)
		if err != nil || usage.Bytes <= limit || usage.Count <= 1 {
			return err
		}
		oldest := db.Model(&raw{}).Select("id").Where("id != ?", keep).Order("created, id").Limit(1)
		if err := db.Where("id = (?)", oldest).Delete(&raw{}).Error; err != nil {
			return err
		}
	}
}
