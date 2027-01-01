package logstore

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/naskighi/codeway-mcp/internal/domain"
	_ "modernc.org/sqlite"
)

// LogEntry aliases domain.LogEntry for convenience across packages.
type LogEntry = domain.LogEntry

// QueryFilters narrows log queries.
type QueryFilters struct {
	Profile string
	Server  string
	Type    string
	Result  string
	From    string
	To      string
	Limit   int
	Offset  int
}

// Store persists structured audit logs in pure-Go SQLite and streams live events.
type Store struct {
	db      *sql.DB
	mu      sync.RWMutex
	subs    map[string]chan domain.LogEntry
	closed  bool
	queue   chan domain.LogEntry
	flushCh chan chan struct{}
	stopCh  chan struct{}
	wg      sync.WaitGroup
}

// Open opens (or creates) logs.db inside logDir with WAL mode and indexes.
func Open(logDir string) (*Store, error) {
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	dbPath := filepath.Join(logDir, "logs.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	_ = os.Chmod(dbPath, 0o600)
	db.SetMaxOpenConns(1) // avoid SQLITE_BUSY on single-writer embedded workload

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA synchronous=NORMAL;",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite pragma %s: %w", pragma, err)
		}
	}

	schema := `
	CREATE TABLE IF NOT EXISTS logs (
		id TEXT PRIMARY KEY,
		timestamp TEXT NOT NULL,
		type TEXT NOT NULL,
		profile TEXT,
		server TEXT,
		instance TEXT,
		tool TEXT,
		event TEXT,
		result TEXT,
		duration_ms INTEGER,
		client_id TEXT,
		parent_id TEXT,
		details TEXT,
		request_payload TEXT,
		response_payload TEXT
	);
	CREATE INDEX IF NOT EXISTS idx_logs_timestamp ON logs(timestamp);
	CREATE INDEX IF NOT EXISTS idx_logs_type ON logs(type);
	CREATE INDEX IF NOT EXISTS idx_logs_profile ON logs(profile);
	CREATE INDEX IF NOT EXISTS idx_logs_server ON logs(server);
	`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create logs schema: %w", err)
	}
	_, _ = db.Exec("ALTER TABLE logs ADD COLUMN parent_id TEXT")
	_, _ = db.Exec("CREATE INDEX IF NOT EXISTS idx_logs_parent_id ON logs(parent_id)")

	st := &Store{
		db:      db,
		subs:    make(map[string]chan domain.LogEntry),
		queue:   make(chan domain.LogEntry, 1024),
		flushCh: make(chan chan struct{}, 16),
		stopCh:  make(chan struct{}),
	}
	st.wg.Add(1)
	go st.writerLoop()
	return st, nil
}

func (s *Store) writerLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	batch := make([]domain.LogEntry, 0, 64)
	commitBatch := func() {
		if len(batch) == 0 {
			return
		}
		tx, err := s.db.Begin()
		if err != nil {
			batch = batch[:0]
			return
		}
		stmt, err := tx.Prepare(`
			INSERT INTO logs (id, timestamp, type, profile, server, instance, tool, event, result, duration_ms, client_id, parent_id, details, request_payload, response_payload)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			_ = tx.Rollback()
			batch = batch[:0]
			return
		}
		for _, entry := range batch {
			_, _ = stmt.Exec(
				entry.ID, entry.Timestamp, entry.Type,
				nullStr(entry.Profile), nullStr(entry.Server), nullStr(entry.Instance),
				nullStr(entry.Tool), nullStr(entry.Event), nullStr(entry.Result),
				nullInt64(entry.DurationMs), nullStr(entry.ClientID), nullStr(entry.ParentID), nullStr(entry.Details),
				nullStr(entry.RequestPayload), nullStr(entry.ResponsePayload),
			)
		}
		_ = stmt.Close()
		_ = tx.Commit()
		batch = batch[:0]
	}

	drainQueue := func() {
		for {
			select {
			case entry := <-s.queue:
				batch = append(batch, entry)
				if len(batch) >= 64 {
					commitBatch()
				}
			default:
				commitBatch()
				return
			}
		}
	}

	for {
		select {
		case entry := <-s.queue:
			batch = append(batch, entry)
			if len(batch) >= 64 {
				commitBatch()
			}
		case <-ticker.C:
			commitBatch()
		case done := <-s.flushCh:
			drainQueue()
			close(done)
		case <-s.stopCh:
			drainQueue()
			return
		}
	}
}

// Flush blocks until all queued log entries have been committed to SQLite.
func (s *Store) Flush() {
	s.mu.RLock()
	closed := s.closed
	s.mu.RUnlock()
	if closed {
		return
	}
	done := make(chan struct{})
	select {
	case s.flushCh <- done:
		select {
		case <-done:
		case <-s.stopCh:
		}
	case <-s.stopCh:
	}
}

// Record inserts a log entry and broadcasts it to live subscribers.
func (s *Store) Record(entry domain.LogEntry) {
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}

	entry.RequestPayload = sanitizePayload(entry.RequestPayload, 32*1024)
	entry.ResponsePayload = sanitizePayload(entry.ResponsePayload, 32*1024)

	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return
	}
	select {
	case s.queue <- entry:
	default:
		// Queue full under extreme burst: fallback to direct insert
		_, _ = s.db.Exec(`
			INSERT INTO logs (id, timestamp, type, profile, server, instance, tool, event, result, duration_ms, client_id, parent_id, details, request_payload, response_payload)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			entry.ID, entry.Timestamp, entry.Type,
			nullStr(entry.Profile), nullStr(entry.Server), nullStr(entry.Instance),
			nullStr(entry.Tool), nullStr(entry.Event), nullStr(entry.Result),
			nullInt64(entry.DurationMs), nullStr(entry.ClientID), nullStr(entry.ParentID), nullStr(entry.Details),
			nullStr(entry.RequestPayload), nullStr(entry.ResponsePayload),
		)
	}
	for _, ch := range s.subs {
		select {
		case ch <- entry:
		default: // drop if subscriber is slow
		}
	}
	s.mu.RUnlock()
}

// Query returns matching log entries ordered newest-first.
func (s *Store) Query(f QueryFilters) ([]domain.LogEntry, error) {
	s.Flush()
	var conds []string
	var args []any
	if f.Profile != "" {
		conds = append(conds, "profile = ?")
		args = append(args, f.Profile)
	}
	if f.Server != "" {
		conds = append(conds, "server = ?")
		args = append(args, f.Server)
	}
	if f.Type != "" {
		conds = append(conds, "(type = ? OR event = ?)")
		args = append(args, f.Type, f.Type)
	}
	if f.Result != "" {
		conds = append(conds, "result = ?")
		args = append(args, f.Result)
	}
	if f.From != "" {
		conds = append(conds, "timestamp >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		conds = append(conds, "timestamp <= ?")
		args = append(args, f.To)
	}

	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	query := fmt.Sprintf(`
		SELECT id, timestamp, type, COALESCE(profile,''), COALESCE(server,''), COALESCE(instance,''),
		       COALESCE(tool,''), COALESCE(event,''), COALESCE(result,''), COALESCE(duration_ms,0),
		       COALESCE(client_id,''), COALESCE(parent_id,''), COALESCE(details,''), COALESCE(request_payload,''), COALESCE(response_payload,'')
		FROM logs %s ORDER BY timestamp DESC LIMIT ? OFFSET ?`, where)
	args = append(args, limit, offset)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.LogEntry
	for rows.Next() {
		var e domain.LogEntry
		if err := rows.Scan(
			&e.ID, &e.Timestamp, &e.Type, &e.Profile, &e.Server, &e.Instance,
			&e.Tool, &e.Event, &e.Result, &e.DurationMs,
			&e.ClientID, &e.ParentID, &e.Details, &e.RequestPayload, &e.ResponsePayload,
		); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GetByID fetches a single log entry by ID.
func (s *Store) GetByID(id string) (*domain.LogEntry, error) {
	s.Flush()
	row := s.db.QueryRow(`
		SELECT id, timestamp, type, COALESCE(profile,''), COALESCE(server,''), COALESCE(instance,''),
		       COALESCE(tool,''), COALESCE(event,''), COALESCE(result,''), COALESCE(duration_ms,0),
		       COALESCE(client_id,''), COALESCE(parent_id,''), COALESCE(details,''), COALESCE(request_payload,''), COALESCE(response_payload,'')
		FROM logs WHERE id = ?`, id)
	var e domain.LogEntry
	err := row.Scan(
		&e.ID, &e.Timestamp, &e.Type, &e.Profile, &e.Server, &e.Instance,
		&e.Tool, &e.Event, &e.Result, &e.DurationMs,
		&e.ClientID, &e.ParentID, &e.Details, &e.RequestPayload, &e.ResponsePayload,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// Subscribe creates a buffered channel receiving live log entries and returns an unsubscribe function.
func (s *Store) Subscribe() (<-chan domain.LogEntry, func()) {
	id := uuid.NewString()
	ch := make(chan domain.LogEntry, 128)
	s.mu.Lock()
	if !s.closed {
		s.subs[id] = ch
	} else {
		close(ch)
	}
	s.mu.Unlock()

	return ch, func() {
		s.mu.Lock()
		if c, ok := s.subs[id]; ok {
			delete(s.subs, id)
			close(c)
		}
		s.mu.Unlock()
	}
}

// Prune deletes entries older than retentionDays.
func (s *Store) Prune(retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		retentionDays = 30
	}
	cutoff := time.Now().UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour).Format(time.RFC3339Nano)
	res, err := s.db.Exec("DELETE FROM logs WHERE timestamp < ?", cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ActivityBucket aggregates One-Shot (code_exec) vs Tool Call counts in a time slice.
type ActivityBucket struct {
	Label     string `json:"label"`
	OneShot   int    `json:"oneShot"`
	ToolCalls int    `json:"toolCalls"`
}

// TokenSavings estimates tokens saved by Code Mode payload filtering and schema hiding.
type TokenSavings struct {
	TotalTokensSaved     int64 `json:"totalTokensSaved"`
	PayloadTokensSaved   int64 `json:"payloadTokensSaved"`
	SchemaTokensSaved    int64 `json:"schemaTokensSaved"`
	RawPayloadBytes      int64 `json:"rawPayloadBytes"`
	ReturnedPayloadBytes int64 `json:"returnedPayloadBytes"`
	PayloadReductionPct  int   `json:"payloadReductionPct"`
	TurnsSaved           int   `json:"turnsSaved"`
	IndexedTools         int   `json:"indexedTools"`
}

// ActivityMetrics summarizes One-Shot vs Tool Call comparison over a requested window.
type ActivityMetrics struct {
	Range          string           `json:"range"`
	TotalOneShot   int              `json:"totalOneShot"`
	TotalToolCalls int              `json:"totalToolCalls"`
	Ratio          float64          `json:"ratio"`
	Buckets        []ActivityBucket `json:"buckets"`
	TokenSavings   *TokenSavings    `json:"tokenSavings,omitempty"`
}

// QueryActivityMetrics aggregates code_exec vs tool_call counts across hour, day, week, or month.
func (s *Store) QueryActivityMetrics(rangeName string) (ActivityMetrics, error) {
	s.Flush()
	now := time.Now()
	var (
		numBuckets int
		step       time.Duration
		labelFmt   string
		normRange  string
	)
	switch strings.ToLower(strings.TrimSpace(rangeName)) {
	case "hour":
		normRange = "hour"
		numBuckets = 12
		step = 5 * time.Minute
		labelFmt = "15:04"
	case "week":
		normRange = "week"
		numBuckets = 7
		step = 24 * time.Hour
		labelFmt = "02/01"
	case "month":
		normRange = "month"
		numBuckets = 10
		step = 3 * 24 * time.Hour
		labelFmt = "02/01"
	default:
		normRange = "day"
		numBuckets = 12
		step = 2 * time.Hour
		labelFmt = "15h"
	}

	window := time.Duration(numBuckets) * step
	start := now.Add(-window)
	buckets := make([]ActivityBucket, numBuckets)
	for i := 0; i < numBuckets; i++ {
		bucketEnd := start.Add(time.Duration(i+1) * step)
		buckets[i].Label = bucketEnd.Local().Format(labelFmt)
	}

	cutoff := start.UTC().Format(time.RFC3339Nano)
	rows, err := s.db.Query(`
		SELECT timestamp, type, COALESCE(LENGTH(response_payload), 0)
		FROM logs
		WHERE timestamp >= ? AND type IN ('code_exec', 'tool_call')
	`, cutoff)
	if err != nil {
		return ActivityMetrics{}, err
	}
	defer rows.Close()

	var totalOneShot, totalToolCalls int
	var rawToolBytes, oneShotRespBytes int64
	for rows.Next() {
		var tsStr, typ string
		var respLen int64
		if err := rows.Scan(&tsStr, &typ, &respLen); err != nil {
			return ActivityMetrics{}, err
		}
		t, err := time.Parse(time.RFC3339Nano, tsStr)
		if err != nil {
			t, err = time.Parse(time.RFC3339, tsStr)
			if err != nil {
				continue
			}
		}
		if t.Before(start) {
			continue
		}
		idx := int(t.Sub(start) / step)
		if idx < 0 {
			idx = 0
		}
		if idx >= numBuckets {
			idx = numBuckets - 1
		}
		if typ == "code_exec" {
			buckets[idx].OneShot++
			totalOneShot++
			oneShotRespBytes += respLen
		} else if typ == "tool_call" {
			buckets[idx].ToolCalls++
			totalToolCalls++
			rawToolBytes += respLen
		}
	}
	if err := rows.Err(); err != nil {
		return ActivityMetrics{}, err
	}

	ratio := 0.0
	if totalOneShot > 0 {
		ratio = float64(int(float64(totalToolCalls)/float64(totalOneShot)*10+0.5)) / 10.0
	}

	turnsSaved := 0
	if totalToolCalls > totalOneShot {
		turnsSaved = totalToolCalls - totalOneShot
	}
	var payloadTokensSaved int64
	payloadReductionPct := 0
	if totalOneShot > 0 && rawToolBytes > oneShotRespBytes {
		savedBytes := rawToolBytes - oneShotRespBytes
		payloadTokensSaved = savedBytes / 4
		payloadReductionPct = int((float64(savedBytes) / float64(rawToolBytes) * 100) + 0.5)
	}

	return ActivityMetrics{
		Range:          normRange,
		TotalOneShot:   totalOneShot,
		TotalToolCalls: totalToolCalls,
		Ratio:          ratio,
		Buckets:        buckets,
		TokenSavings: &TokenSavings{
			TotalTokensSaved:     payloadTokensSaved,
			PayloadTokensSaved:   payloadTokensSaved,
			RawPayloadBytes:      rawToolBytes,
			ReturnedPayloadBytes: oneShotRespBytes,
			PayloadReductionPct:  payloadReductionPct,
			TurnsSaved:           turnsSaved,
		},
	}, nil
}

// Close flushes pending logs, closes the database and subscriber channels.
func (s *Store) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.stopCh)
	for id, ch := range s.subs {
		delete(s.subs, id)
		close(ch)
	}
	s.mu.Unlock()
	s.wg.Wait()
	return s.db.Close()
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

var secretKeyValRe = regexp.MustCompile(`(?i)("(?:password|passwd|secret|token|apiKey|api_key|access_token|refresh_token|authorization|clientSecret|client_secret)"\s*:\s*)"([^"\\]|\\.)*"`)

func sanitizePayload(s string, maxBytes int) string {
	if s == "" {
		return ""
	}
	s = secretKeyValRe.ReplaceAllString(s, `$1"[REDACTED]"`)
	if maxBytes > 0 && len(s) > maxBytes {
		return s[:maxBytes] + "... [truncated]"
	}
	return s
}
