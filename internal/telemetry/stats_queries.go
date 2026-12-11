package telemetry

import (
	"database/sql"
	"fmt"
	"time"
)

// StatsFilter 是所有统计查询的通用过滤条件。
type StatsFilter struct {
	From         *time.Time
	To           *time.Time
	RunNames     []string
	Characters   []string
	Difficulties []string
	Mode         HistoryMode // 默认只查 productive_farming
}

// RuneDropStat 单个符文的掉落/拾取统计。
type RuneDropStat struct {
	BaseCode   string `json:"base_code"`
	ItemName   string `json:"item_name"`
	DropSeen   int    `json:"drop_seen"`
	PickedUp   int    `json:"picked_up"`
	Stashed    int    `json:"stashed"`
	Sold       int    `json:"sold"`
	Dropped    int    `json:"dropped"`
	FirstSeen  string `json:"first_seen"`
	LastSeen   string `json:"last_seen"`
}

// ItemDropStat 通用物品掉落统计（非符文）。
type ItemDropStat struct {
	ItemKey  string `json:"item_key"`
	ItemName string `json:"item_name"`
	BaseCode string `json:"base_code"`
	Quality  string `json:"quality"`
	Seen     int    `json:"seen"`
	PickedUp int    `json:"picked_up"`
	Stashed  int    `json:"stashed"`
	Sold     int    `json:"sold"`
}

// RunYieldStat 单次 run 的收益摘要。
type RunYieldStat struct {
	RunID      string `json:"run_id"`
	RunName    string `json:"run_name"`
	StartedAt  string `json:"started_at"`
	DurationMs int64  `json:"duration_ms"`
	Seen       int    `json:"seen"`
	PickedUp   int    `json:"picked_up"`
	Stashed    int    `json:"stashed"`
	Sold       int    `json:"sold"`
	Chests     int    `json:"chests"`
}

// OverallStats 总体统计摘要。
type OverallStats struct {
	TotalRuns       int     `json:"total_runs"`
	SuccessfulRuns  int     `json:"successful_runs"`
	TotalDrops      int     `json:"total_drops"`
	TotalPickups    int     `json:"total_pickups"`
	TotalStashed    int     `json:"total_stashed"`
	TotalSold       int     `json:"total_sold"`
	TotalChests     int     `json:"total_chests"`
	AvgRunMs        float64 `json:"avg_run_ms"`
	PickupRate      float64 `json:"pickup_rate"`
	StashRate       float64 `json:"stash_rate"`
}

// ChestStat 宝箱开启统计。
type ChestStat struct {
	RunName  string `json:"run_name"`
	Opened   int    `json:"opened"`
	Skipped  int    `json:"skipped"`
}

// buildWhere 根据 StatsFilter 构建 WHERE 子句和参数列表。
func (f StatsFilter) buildWhere(table string) (string, []any) {
	var conditions []string
	var args []any
	prefix := ""
	if table != "" {
		prefix = table + "."
	}
	if f.From != nil {
		conditions = append(conditions, prefix+"timestamp >= ?")
		args = append(args, f.From.Format(time.RFC3339))
	}
	if f.To != nil {
		conditions = append(conditions, prefix+"timestamp <= ?")
		args = append(args, f.To.Format(time.RFC3339))
	}
	if len(f.RunNames) > 0 {
		ph := placeholders(len(f.RunNames))
		conditions = append(conditions, prefix+"run_name IN ("+ph+")")
		for _, r := range f.RunNames {
			args = append(args, r)
		}
	}
	if len(f.Characters) > 0 {
		ph := placeholders(len(f.Characters))
		conditions = append(conditions, prefix+"character IN ("+ph+")")
		for _, c := range f.Characters {
			args = append(args, c)
		}
	}
	if len(f.Difficulties) > 0 {
		ph := placeholders(len(f.Difficulties))
		conditions = append(conditions, prefix+"difficulty IN ("+ph+")")
		for _, d := range f.Difficulties {
			args = append(args, d)
		}
	}
	mode := f.Mode
	if mode == "" {
		mode = HistoryModeProductiveFarming
	}
	if mode != "" {
		conditions = append(conditions, prefix+"mode = ?")
		args = append(args, string(mode))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + join(conditions, " AND ")
	}
	return where, args
}

// QueryRuneDrops 查询符文级别的掉落/拾取统计。baseCodes 为空时返回所有符文。
func (s *StatsStore) QueryRuneDrops(f StatsFilter, baseCodes []string) ([]RuneDropStat, error) {
	if s == nil {
		return nil, fmt.Errorf("stats store is nil")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	where, args := f.buildWhere("")
	if len(baseCodes) > 0 {
		ph := placeholders(len(baseCodes))
		where += fmt.Sprintf(" AND base_code IN (%s)", ph)
		for _, c := range baseCodes {
			args = append(args, c)
		}
	}

	query := fmt.Sprintf(`
		SELECT base_code,
			MAX(item_name) as item_name,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as drop_seen,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as picked_up,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as stashed,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as sold,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as dropped,
			MIN(timestamp) as first_seen,
			MAX(timestamp) as last_seen
		FROM item_events%s
		GROUP BY base_code
		HAVING picked_up > 0 OR drop_seen > 0
		ORDER BY picked_up DESC
	`, DropSeen, PickupSuccess, StashSuccess, SellSuccess, ItemDropped, where)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query rune drops: %w", err)
	}
	defer rows.Close()

	var result []RuneDropStat
	for rows.Next() {
		var r RuneDropStat
		if err := rows.Scan(&r.BaseCode, &r.ItemName, &r.DropSeen, &r.PickedUp,
			&r.Stashed, &r.Sold, &r.Dropped, &r.FirstSeen, &r.LastSeen); err != nil {
			return nil, fmt.Errorf("scan rune drop: %w", err)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// QueryTopItems 查询掉落次数最多的物品（排除符文单独统计）。
func (s *StatsStore) QueryTopItems(f StatsFilter, limit int) ([]ItemDropStat, error) {
	if s == nil {
		return nil, fmt.Errorf("stats store is nil")
	}
	if limit <= 0 {
		limit = 50
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	where, args := f.buildWhere("")
	query := fmt.Sprintf(`
		SELECT item_key,
			MAX(item_name) as item_name,
			MAX(base_code) as base_code,
			MAX(quality) as quality,
			SUM(CASE WHEN event IN ('%s','%s') THEN 1 ELSE 0 END) as seen,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as picked_up,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as stashed,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as sold
		FROM item_events%s
		GROUP BY item_key
		HAVING seen > 0
		ORDER BY seen DESC
		LIMIT ?
	`, DropSeen, PickitMatch, PickupSuccess, StashSuccess, SellSuccess, where)
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query top items: %w", err)
	}
	defer rows.Close()

	var result []ItemDropStat
	for rows.Next() {
		var r ItemDropStat
		if err := rows.Scan(&r.ItemKey, &r.ItemName, &r.BaseCode, &r.Quality,
			&r.Seen, &r.PickedUp, &r.Stashed, &r.Sold); err != nil {
			return nil, fmt.Errorf("scan item stat: %w", err)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// QueryRunYields 返回每次 run 的收益摘要，按开始时间倒序。
func (s *StatsStore) QueryRunYields(f StatsFilter, limit int) ([]RunYieldStat, error) {
	if s == nil {
		return nil, fmt.Errorf("stats store is nil")
	}
	if limit <= 0 {
		limit = 100
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	where, args := f.buildWhere("e")
	query := fmt.Sprintf(`
		SELECT e.run_id,
			MAX(e.run_name) as run_name,
			MIN(e.timestamp) as started_at,
			0 as duration_ms,
			SUM(CASE WHEN e.event IN ('%s','%s') THEN 1 ELSE 0 END) as seen,
			SUM(CASE WHEN e.event = '%s' THEN 1 ELSE 0 END) as picked_up,
			SUM(CASE WHEN e.event = '%s' THEN 1 ELSE 0 END) as stashed,
			SUM(CASE WHEN e.event = '%s' THEN 1 ELSE 0 END) as sold,
			SUM(CASE WHEN e.event = '%s' THEN 1 ELSE 0 END) as chests
		FROM item_events e%s
		GROUP BY e.run_id
		ORDER BY started_at DESC
		LIMIT ?
	`, DropSeen, PickitMatch, PickupSuccess, StashSuccess, SellSuccess, ChestOpened, where)
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query run yields: %w", err)
	}
	defer rows.Close()

	var result []RunYieldStat
	for rows.Next() {
		var r RunYieldStat
		if err := rows.Scan(&r.RunID, &r.RunName, &r.StartedAt, &r.DurationMs,
			&r.Seen, &r.PickedUp, &r.Stashed, &r.Sold, &r.Chests); err != nil {
			return nil, fmt.Errorf("scan run yield: %w", err)
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// QueryOverallStats 返回总体聚合数字。
func (s *StatsStore) QueryOverallStats(f StatsFilter) (*OverallStats, error) {
	if s == nil {
		return nil, fmt.Errorf("stats store is nil")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	where, args := f.buildWhere("")

	// 物品事件统计。
	itemQuery := fmt.Sprintf(`
		SELECT
			SUM(CASE WHEN event IN ('%s','%s') THEN 1 ELSE 0 END),
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END),
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END),
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END),
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END)
		FROM item_events%s
	`, DropSeen, PickitMatch, PickupSuccess, StashSuccess, SellSuccess, ChestOpened, where)

	var stats OverallStats
	row := s.db.QueryRow(itemQuery, args...)
	if err := row.Scan(&stats.TotalDrops, &stats.TotalPickups, &stats.TotalStashed,
		&stats.TotalSold, &stats.TotalChests); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("query overall item stats: %w", err)
	}

	// Run 统计。
	runWhere, runArgs := f.buildRunWhere()
	runQuery := fmt.Sprintf(`
		SELECT COUNT(*),
			SUM(CASE WHEN outcome = '%s' THEN 1 ELSE 0 END)
		FROM run_summaries%s
	`, HistoryOutcomeSuccess, runWhere)
	row = s.db.QueryRow(runQuery, runArgs...)
	if err := row.Scan(&stats.TotalRuns, &stats.SuccessfulRuns); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("query overall run stats: %w", err)
	}

	// 计算比率。
	if stats.TotalDrops > 0 {
		stats.PickupRate = float64(stats.TotalPickups) / float64(stats.TotalDrops)
	}
	if stats.TotalPickups > 0 {
		stats.StashRate = float64(stats.TotalStashed) / float64(stats.TotalPickups)
	}
	return &stats, nil
}

// QueryChestStats 按 run 类型聚合宝箱开启/跳过数。
func (s *StatsStore) QueryChestStats(f StatsFilter) ([]ChestStat, error) {
	if s == nil {
		return nil, fmt.Errorf("stats store is nil")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	where, args := f.buildWhere("")
	// 追加宝箱事件过滤。
	chestFilter := fmt.Sprintf("event IN ('%s','%s')", ChestOpened, ChestSkipped)
	if where == "" {
		where = " WHERE " + chestFilter
	} else {
		where += " AND " + chestFilter
	}
	query := fmt.Sprintf(`
		SELECT run_name,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as opened,
			SUM(CASE WHEN event = '%s' THEN 1 ELSE 0 END) as skipped
		FROM item_events%s
		GROUP BY run_name
		ORDER BY opened DESC
	`, ChestOpened, ChestSkipped, where)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query chest stats: %w", err)
	}
	defer rows.Close()

	var result []ChestStat
	for rows.Next() {
		var c ChestStat
		if err := rows.Scan(&c.RunName, &c.Opened, &c.Skipped); err != nil {
			return nil, fmt.Errorf("scan chest stat: %w", err)
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

// buildRunWhere 为 run_summaries 表构建过滤条件（字段名略有不同）。
func (f StatsFilter) buildRunWhere() (string, []any) {
	var conditions []string
	var args []any
	if f.From != nil {
		conditions = append(conditions, "started_at >= ?")
		args = append(args, f.From.Format(time.RFC3339))
	}
	if f.To != nil {
		conditions = append(conditions, "started_at <= ?")
		args = append(args, f.To.Format(time.RFC3339))
	}
	if len(f.RunNames) > 0 {
		ph := placeholders(len(f.RunNames))
		conditions = append(conditions, "run_name IN ("+ph+")")
		for _, r := range f.RunNames {
			args = append(args, r)
		}
	}
	if len(f.Characters) > 0 {
		ph := placeholders(len(f.Characters))
		conditions = append(conditions, "character IN ("+ph+")")
		for _, c := range f.Characters {
			args = append(args, c)
		}
	}
	if len(f.Difficulties) > 0 {
		ph := placeholders(len(f.Difficulties))
		conditions = append(conditions, "difficulty IN ("+ph+")")
		for _, d := range f.Difficulties {
			args = append(args, d)
		}
	}
	mode := f.Mode
	if mode == "" {
		mode = HistoryModeProductiveFarming
	}
	if mode != "" {
		conditions = append(conditions, "mode = ?")
		args = append(args, string(mode))
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + join(conditions, " AND ")
	}
	return where, args
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	result := "?"
	for i := 1; i < n; i++ {
		result += ",?"
	}
	return result
}

func join(parts []string, sep string) string {
	if len(parts) == 0 {
		return ""
	}
	result := parts[0]
	for _, p := range parts[1:] {
		result += sep + p
	}
	return result
}
