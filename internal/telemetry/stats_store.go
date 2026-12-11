// Package telemetry 中的 StatsStore 提供基于 SQLite 的掉落/拾取统计缓存，
// 支持复杂聚合查询而无需重复解析 JSONL 文件。JSONL 仍然是唯一权威写入目标，
// StatsStore 仅作为派生的可重建统计视图。
package telemetry

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const statsDBFilename = "stats.db"

// StatsStore 管理一个 SQLite 数据库，存放从遥测事件导入的结构化掉落统计。
// 生命周期与 HistoryIndex 平行：HistoryIndex 刷新时触发增量导入，
// 查询通过 StatsStore 的方法直接走 SQL。数据库文件损坏时可删除重建。
type StatsStore struct {
	mu       sync.RWMutex
	db       *sql.DB
	path     string
	imported map[string]string // runID → fingerprint，标记已导入的 run
}

// NewStatsStore 打开或创建位于 directory 下的 SQLite 数据库，执行 schema 迁移，
// 并加载已导入 run 的指纹记录。directory 不存在时返回错误。
func NewStatsStore(directory string) (*StatsStore, error) {
	dbPath := filepath.Join(directory, statsDBFilename)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open stats db: %w", err)
	}
	// 启用 WAL 模式提高并发读性能，设置 busy_timeout 防止瞬态锁冲突。
	if _, err := db.Exec("PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("stats db pragma: %w", err)
	}
	if err := ensureStatsSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	s := &StatsStore{db: db, path: dbPath, imported: make(map[string]string)}
	if err := s.loadImportedFingerprints(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close 关闭底层数据库连接。幂等调用安全。
func (s *StatsStore) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		err := s.db.Close()
		s.db = nil
		return err
	}
	return nil
}

// Path 返回数据库文件路径。
func (s *StatsStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// ImportRuns 增量导入：只处理 importFingerprints 中不存在或指纹已变化的 run。
// runs 来自 HistoryIndex.Refresh() 产出的完整 HistoryRun 列表。
func (s *StatsStore) ImportRuns(runs []HistoryRun) error {
	if s == nil || len(runs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	// 收集需要导入的 run。
	type pending struct {
		run         HistoryRun
		fingerprint string
	}
	var toImport []pending
	for _, run := range runs {
		fp := runFingerprint(run)
		if existing, ok := s.imported[run.RunID]; ok && existing == fp {
			continue
		}
		toImport = append(toImport, pending{run: run, fingerprint: fp})
	}
	if len(toImport) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("stats import begin tx: %w", err)
	}
	// 先删除旧行（重新导入的 run 需要覆盖）。
	delStmt, err := tx.Prepare("DELETE FROM item_events WHERE run_id = ?")
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("stats import prepare delete: %w", err)
	}
	insStmt, err := tx.Prepare(`INSERT INTO item_events (
		timestamp, event, run_id, session_id, character, difficulty, run_name,
		mode, area_id, unit_id, base_code, item_key, item_name, quality, code,
		pickit_action, boss_id, boss_name, reason
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = delStmt.Close()
		_ = tx.Rollback()
		return fmt.Errorf("stats import prepare insert: %w", err)
	}
	// 同时写入 run_summaries 用于快速分母统计。
	runStmt, err := tx.Prepare(`INSERT OR REPLACE INTO run_summaries (
		run_id, session_id, character, difficulty, run_name, mode,
		started_at, ended_at, outcome, route_id
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = insStmt.Close()
		_ = delStmt.Close()
		_ = tx.Rollback()
		return fmt.Errorf("stats import prepare run: %w", err)
	}

	for _, p := range toImport {
		if _, err := delStmt.Exec(p.run.RunID); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("stats import delete run %s: %w", p.run.RunID, err)
		}
		// 写入 item 相关事件。
		for _, event := range p.run.Events {
			if !isItemStatEvent(event.Event) {
				continue
			}
			endedAt := ""
			if p.run.EndedAt != nil {
				endedAt = p.run.EndedAt.Format(time.RFC3339)
			}
			_ = endedAt // run_summaries 单独处理
			if _, err := insStmt.Exec(
				event.Timestamp.Format(time.RFC3339),
				string(event.Event),
				firstNonEmpty(event.RunID, p.run.RunID),
				firstNonEmpty(event.SessionID, p.run.SessionID),
				firstNonEmpty(event.Character, p.run.Character),
				firstNonEmpty(event.Difficulty, p.run.Difficulty),
				firstNonEmpty(event.Run, p.run.Run),
				string(firstNonEmptyMode(event, p.run)),
				event.AreaID,
				event.UnitID,
				event.BaseCode,
				event.ItemKey,
				event.ItemName,
				event.Quality,
				event.Code,
				event.PickitAction,
				event.BossID,
				event.BossName,
				event.Reason,
			); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("stats import insert event: %w", err)
			}
		}
		// 写入 run 摘要。
		var endedAtStr sql.NullString
		if p.run.EndedAt != nil {
			endedAtStr = sql.NullString{String: p.run.EndedAt.Format(time.RFC3339), Valid: true}
		}
		if _, err := runStmt.Exec(
			p.run.RunID, p.run.SessionID, p.run.Character, p.run.Difficulty,
			p.run.Run, string(p.run.Mode),
			p.run.StartedAt.Format(time.RFC3339),
			endedAtStr, string(p.run.Outcome), p.run.RouteID,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("stats import run summary: %w", err)
		}
		s.imported[p.run.RunID] = p.fingerprint
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("stats import commit: %w", err)
	}
	// 持久化指纹。
	return s.saveImportedFingerprints()
}

// isItemStatEvent 判断事件是否属于掉落/拾取统计相关。
func isItemStatEvent(name EventName) bool {
	switch name {
	case DropSeen, PickitMatch, PickupAttempt, PickupSuccess, PickupFailed,
		StashAttempt, StashSuccess, SellSuccess, TrashSellSuccess, ItemDropped,
		BossKillConfirmed, ChestOpened, ChestSkipped:
		return true
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmptyMode(event Event, run HistoryRun) HistoryMode {
	if event.Mode != "" {
		return event.Mode
	}
	return run.Mode
}

// runFingerprint 生成 run 内容的轻量指纹，用于判断是否需要重新导入。
// 使用 run 的 Events 数量 + 最后一个事件的 timestamp 作为快速标识。
func runFingerprint(run HistoryRun) string {
	n := len(run.Events)
	var lastTS string
	if n > 0 {
		lastTS = run.Events[n-1].Timestamp.Format(time.RFC3339Nano)
	}
	return fmt.Sprintf("%d|%s|%s", n, lastTS, run.Outcome)
}

// ensureStatsSchema 创建表如果不存在。
func ensureStatsSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS item_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		event TEXT NOT NULL,
		run_id TEXT NOT NULL,
		session_id TEXT DEFAULT '',
		character TEXT DEFAULT '',
		difficulty TEXT DEFAULT '',
		run_name TEXT DEFAULT '',
		mode TEXT DEFAULT '',
		area_id INTEGER DEFAULT 0,
		unit_id INTEGER DEFAULT 0,
		base_code TEXT DEFAULT '',
		item_key TEXT DEFAULT '',
		item_name TEXT DEFAULT '',
		quality TEXT DEFAULT '',
		code TEXT DEFAULT '',
		pickit_action TEXT DEFAULT '',
		boss_id TEXT DEFAULT '',
		boss_name TEXT DEFAULT '',
		reason TEXT DEFAULT ''
	);

	CREATE INDEX IF NOT EXISTS idx_item_events_timestamp ON item_events(timestamp);
	CREATE INDEX IF NOT EXISTS idx_item_events_event ON item_events(event);
	CREATE INDEX IF NOT EXISTS idx_item_events_run_id ON item_events(run_id);
	CREATE INDEX IF NOT EXISTS idx_item_events_base_code ON item_events(base_code);
	CREATE INDEX IF NOT EXISTS idx_item_events_item_key ON item_events(item_key);
	CREATE INDEX IF NOT EXISTS idx_item_events_pickit_action ON item_events(pickit_action);
	CREATE INDEX IF NOT EXISTS idx_item_events_run_name ON item_events(run_name);
	CREATE INDEX IF NOT EXISTS idx_item_events_difficulty ON item_events(difficulty);

	CREATE TABLE IF NOT EXISTS run_summaries (
		run_id TEXT PRIMARY KEY,
		session_id TEXT DEFAULT '',
		character TEXT DEFAULT '',
		difficulty TEXT DEFAULT '',
		run_name TEXT DEFAULT '',
		mode TEXT DEFAULT '',
		started_at TEXT NOT NULL,
		ended_at TEXT,
		outcome TEXT DEFAULT '',
		route_id TEXT DEFAULT ''
	);

	CREATE INDEX IF NOT EXISTS idx_run_summaries_started ON run_summaries(started_at);
	CREATE INDEX IF NOT EXISTS idx_run_summaries_mode ON run_summaries(mode);

	CREATE TABLE IF NOT EXISTS import_meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create stats schema: %w", err)
	}
	return nil
}

// loadImportedFingerprints 从 import_meta 表恢复已导入 run 的指纹。
func (s *StatsStore) loadImportedFingerprints() error {
	rows, err := s.db.Query("SELECT key, value FROM import_meta WHERE key LIKE 'fp:%'")
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("load fingerprints: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return err
		}
		runID := key[3:] // 去掉 "fp:" 前缀
		s.imported[runID] = value
	}
	return rows.Err()
}

// saveImportedFingerprints 将所有指纹持久化到 import_meta 表。
func (s *StatsStore) saveImportedFingerprints() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM import_meta WHERE key LIKE 'fp:%'"); err != nil {
		_ = tx.Rollback()
		return err
	}
	stmt, err := tx.Prepare("INSERT INTO import_meta (key, value) VALUES (?, ?)")
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()
	for runID, fp := range s.imported {
		if _, err := stmt.Exec("fp:"+runID, fp); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
