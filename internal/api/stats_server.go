package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Tyniann/d2r-offline-farming-bot/internal/telemetry"
)

// statsBackend 抽象统计查询所需的后端能力。
type statsBackend interface {
	StatsStore() *telemetry.StatsStore
}

func (s *Server) statsStore() *telemetry.StatsStore {
	backend, ok := s.backend.(statsBackend)
	if !ok {
		return nil
	}
	return backend.StatsStore()
}

// handleStatsOverall 返回总体统计摘要（总局数、总掉落、拾取率等）。
func (s *Server) handleStatsOverall(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet, s) {
		return
	}
	store := s.statsStore()
	if store == nil {
		writeStatsUnavailable(w)
		return
	}
	filter := parseStatsFilter(r)
	stats, err := store.QueryOverallStats(filter)
	if err != nil {
		writeStatsError(w, err)
		return
	}
	writeStatsJSON(w, stats)
}

// handleStatsRunes 返回符文掉落分布，可选 ?codes=r24,r25 过滤。
func (s *Server) handleStatsRunes(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet, s) {
		return
	}
	store := s.statsStore()
	if store == nil {
		writeStatsUnavailable(w)
		return
	}
	filter := parseStatsFilter(r)
	codes := splitCSV(r.URL.Query().Get("codes"))
	stats, err := store.QueryRuneDrops(filter, codes)
	if err != nil {
		writeStatsError(w, err)
		return
	}
	if stats == nil {
		stats = []telemetry.RuneDropStat{}
	}
	writeStatsJSON(w, stats)
}

// handleStatsItems 返回掉落次数最多的物品，?limit=50。
func (s *Server) handleStatsItems(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet, s) {
		return
	}
	store := s.statsStore()
	if store == nil {
		writeStatsUnavailable(w)
		return
	}
	filter := parseStatsFilter(r)
	limit := queryInt(r, "limit", 50)
	stats, err := store.QueryTopItems(filter, limit)
	if err != nil {
		writeStatsError(w, err)
		return
	}
	if stats == nil {
		stats = []telemetry.ItemDropStat{}
	}
	writeStatsJSON(w, stats)
}

// handleStatsRuns 返回每次 run 的收益列表，?limit=100。
func (s *Server) handleStatsRuns(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet, s) {
		return
	}
	store := s.statsStore()
	if store == nil {
		writeStatsUnavailable(w)
		return
	}
	filter := parseStatsFilter(r)
	limit := queryInt(r, "limit", 100)
	stats, err := store.QueryRunYields(filter, limit)
	if err != nil {
		writeStatsError(w, err)
		return
	}
	if stats == nil {
		stats = []telemetry.RunYieldStat{}
	}
	writeStatsJSON(w, stats)
}

// handleStatsChests 返回宝箱开启统计按 run 分组。
func (s *Server) handleStatsChests(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet, s) {
		return
	}
	store := s.statsStore()
	if store == nil {
		writeStatsUnavailable(w)
		return
	}
	filter := parseStatsFilter(r)
	stats, err := store.QueryChestStats(filter)
	if err != nil {
		writeStatsError(w, err)
		return
	}
	if stats == nil {
		stats = []telemetry.ChestStat{}
	}
	writeStatsJSON(w, stats)
}

// parseStatsFilter 从查询参数中提取通用过滤条件。
// 支持：?from=2026-12-01&to=2026-12-11&runs=countess,cows&characters=MrBones&difficulties=hell
func parseStatsFilter(r *http.Request) telemetry.StatsFilter {
	q := r.URL.Query()
	var f telemetry.StatsFilter
	if from := q.Get("from"); from != "" {
		if t, err := time.Parse("2006-01-02", from); err == nil {
			f.From = &t
		} else if t, err := time.Parse(time.RFC3339, from); err == nil {
			f.From = &t
		}
	}
	if to := q.Get("to"); to != "" {
		if t, err := time.Parse("2006-01-02", to); err == nil {
			end := t.Add(24*time.Hour - time.Second)
			f.To = &end
		} else if t, err := time.Parse(time.RFC3339, to); err == nil {
			f.To = &t
		}
	}
	if runs := q.Get("runs"); runs != "" {
		f.RunNames = splitCSV(runs)
	}
	if chars := q.Get("characters"); chars != "" {
		f.Characters = splitCSV(chars)
	}
	if diffs := q.Get("difficulties"); diffs != "" {
		f.Difficulties = splitCSV(diffs)
	}
	if mode := q.Get("mode"); mode != "" {
		f.Mode = telemetry.HistoryMode(mode)
	}
	return f
}

func splitCSV(s string) []string {
	var result []string
	for _, part := range splitComma(s) {
		if trimmed := trimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func splitComma(s string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && s[start] == ' ' {
		start++
	}
	for end > start && s[end-1] == ' ' {
		end--
	}
	return s[start:end]
}

func queryInt(r *http.Request, key string, fallback int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func writeStatsJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(data); err != nil {
		// 响应头已发送，无法回退错误码。
		_, _ = fmt.Fprintf(w, `{"error":"encode failed"}`)
	}
}

func writeStatsUnavailable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`{"error":"stats_unavailable","message":"SQLite 统计缓存未就绪"}`))
}

func writeStatsError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	payload, _ := json.Marshal(map[string]string{"error": "stats_query_failed", "message": err.Error()})
	_, _ = w.Write(payload)
}
