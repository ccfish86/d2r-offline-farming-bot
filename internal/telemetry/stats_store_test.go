package telemetry

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStatsStoreImportAndQuery(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStatsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 验证数据库文件已创建。
	if got := filepath.Base(store.Path()); got != "stats.db" {
		t.Fatalf("unexpected path %q", store.Path())
	}

	// 构造两个 run 的事件数据。
	started := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	runs := []HistoryRun{
		{
			RunID: "countess-x", SessionID: "s1", Character: "Mage", Difficulty: "nightmare",
			Run: "countess", Mode: HistoryModeProductiveFarming,
			StartedAt: started, Outcome: HistoryOutcomeSuccess, RouteID: "r1",
			Events: []Event{
				{Timestamp: started, Event: RunContext, RunID: "countess-x", Mode: HistoryModeProductiveFarming},
				{Timestamp: started.Add(time.Second), Event: DropSeen, RunID: "countess-x", UnitID: 10, BaseCode: "r24", ItemKey: "base:r24:normal", ItemName: "Kor Rune", Code: "r24"},
				{Timestamp: started.Add(2 * time.Second), Event: PickitMatch, RunID: "countess-x", UnitID: 10, BaseCode: "r24", ItemKey: "base:r24:normal", ItemName: "Kor Rune", PickitAction: "keep"},
				{Timestamp: started.Add(3 * time.Second), Event: PickupSuccess, RunID: "countess-x", UnitID: 10, BaseCode: "r24", ItemKey: "base:r24:normal", ItemName: "Kor Rune", PickitAction: "keep"},
				{Timestamp: started.Add(4 * time.Second), Event: StashSuccess, RunID: "countess-x", UnitID: 10, BaseCode: "r24", ItemKey: "base:r24:normal", ItemName: "Kor Rune", PickitAction: "keep"},
				{Timestamp: started.Add(5 * time.Second), Event: ChestOpened, RunID: "countess-x", UnitID: 20},
			},
		},
		{
			RunID: "mephisto-y", SessionID: "s1", Character: "Mage", Difficulty: "hell",
			Run: "mephisto", Mode: HistoryModeProductiveFarming,
			StartedAt: started.Add(time.Hour), Outcome: HistoryOutcomeSuccess, RouteID: "r2",
			Events: []Event{
				{Timestamp: started.Add(time.Hour), Event: RunContext, RunID: "mephisto-y", Mode: HistoryModeProductiveFarming},
				{Timestamp: started.Add(time.Hour + time.Second), Event: DropSeen, RunID: "mephisto-y", UnitID: 30, BaseCode: "r25", ItemKey: "base:r25:normal", ItemName: "Gul Rune", Code: "r25"},
				{Timestamp: started.Add(time.Hour + 2 * time.Second), Event: PickupSuccess, RunID: "mephisto-y", UnitID: 30, BaseCode: "r25", ItemKey: "base:r25:normal", ItemName: "Gul Rune", PickitAction: "keep"},
				{Timestamp: started.Add(time.Hour + 3 * time.Second), Event: SellSuccess, RunID: "mephisto-y", UnitID: 30, BaseCode: "r25", ItemKey: "base:r25:normal", ItemName: "Gul Rune", PickitAction: "sell"},
			},
		},
	}

	// 导入。
	if err := store.ImportRuns(runs); err != nil {
		t.Fatal(err)
	}

	// 幂等导入：相同指纹不重复。
	if err := store.ImportRuns(runs); err != nil {
		t.Fatal(err)
	}

	// 查询符文。
	filter := StatsFilter{Mode: HistoryModeProductiveFarming}
	runes, err := store.QueryRuneDrops(filter, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(runes) != 2 {
		t.Fatalf("rune count=%d want 2", len(runes))
	}
	// 按 picked_up 倒序，r24 有 stash 也有 pickup，r25 有 pickup 和 sell。
	found := map[string]RuneDropStat{}
	for _, r := range runes {
		found[r.BaseCode] = r
	}
	if r := found["r24"]; r.DropSeen != 1 || r.PickedUp != 1 || r.Stashed != 1 {
		t.Fatalf("r24 stat=%+v", r)
	}
	if r := found["r25"]; r.DropSeen != 1 || r.PickedUp != 1 || r.Sold != 1 {
		t.Fatalf("r25 stat=%+v", r)
	}

	// 查询总体。
	overall, err := store.QueryOverallStats(filter)
	if err != nil {
		t.Fatal(err)
	}
	if overall.TotalRuns != 2 || overall.SuccessfulRuns != 2 {
		t.Fatalf("overall runs=%+v", overall)
	}
	if overall.TotalChests != 1 {
		t.Fatalf("chests=%d want 1", overall.TotalChests)
	}

	// 查询 run 收益。
	yields, err := store.QueryRunYields(filter, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(yields) != 2 {
		t.Fatalf("yields=%d want 2", len(yields))
	}
	// 按时间倒序，mephisto-y 应排第一。
	if yields[0].RunID != "mephisto-y" {
		t.Fatalf("first yield=%s", yields[0].RunID)
	}

	// 宝箱统计。
	chests, err := store.QueryChestStats(filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(chests) != 1 || chests[0].RunName != "countess" || chests[0].Opened != 1 {
		t.Fatalf("chests=%+v", chests)
	}
}

func TestStatsStoreFilterByDate(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStatsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	runs := []HistoryRun{
		{
			RunID: "old-run", SessionID: "s1", Character: "X", Difficulty: "normal",
			Run: "countess", Mode: HistoryModeProductiveFarming,
			StartedAt: base, Outcome: HistoryOutcomeSuccess,
			Events: []Event{
				{Timestamp: base, Event: RunContext, RunID: "old-run", Mode: HistoryModeProductiveFarming},
				{Timestamp: base.Add(time.Second), Event: DropSeen, RunID: "old-run", UnitID: 1, BaseCode: "r01", ItemKey: "base:r01:normal", ItemName: "El Rune"},
			},
		},
		{
			RunID: "new-run", SessionID: "s1", Character: "X", Difficulty: "normal",
			Run: "countess", Mode: HistoryModeProductiveFarming,
			StartedAt: base.Add(72 * time.Hour), Outcome: HistoryOutcomeSuccess,
			Events: []Event{
				{Timestamp: base.Add(72 * time.Hour), Event: RunContext, RunID: "new-run", Mode: HistoryModeProductiveFarming},
				{Timestamp: base.Add(72*time.Hour + time.Second), Event: DropSeen, RunID: "new-run", UnitID: 2, BaseCode: "r02", ItemKey: "base:r02:normal", ItemName: "Eld Rune"},
			},
		},
	}
	if err := store.ImportRuns(runs); err != nil {
		t.Fatal(err)
	}

	// 只查第一天的。
	from := base
	to := base.Add(24 * time.Hour)
	filter := StatsFilter{From: &from, To: &to, Mode: HistoryModeProductiveFarming}
	yields, err := store.QueryRunYields(filter, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(yields) != 1 || yields[0].RunID != "old-run" {
		t.Fatalf("filtered yields=%+v", yields)
	}
}

func TestStatsStoreReopenPersistence(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStatsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	runs := []HistoryRun{{
		RunID: "persist-a", SessionID: "s1", Character: "X", Difficulty: "hell",
		Run: "cows", Mode: HistoryModeProductiveFarming,
		StartedAt: base, Outcome: HistoryOutcomeSuccess,
		Events: []Event{
			{Timestamp: base, Event: RunContext, RunID: "persist-a", Mode: HistoryModeProductiveFarming},
			{Timestamp: base.Add(time.Second), Event: PickupSuccess, RunID: "persist-a", UnitID: 5, BaseCode: "r31", ItemKey: "base:r31:normal", ItemName: "Jah Rune", PickitAction: "keep"},
		},
	}}
	if err := store.ImportRuns(runs); err != nil {
		t.Fatal(err)
	}
	store.Close()

	// 重新打开，验证数据持久。
	store2, err := NewStatsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	filter := StatsFilter{Mode: HistoryModeProductiveFarming}
	runeStats, err := store2.QueryRuneDrops(filter, []string{"r31"})
	if err != nil {
		t.Fatal(err)
	}
	if len(runeStats) != 1 || runeStats[0].PickedUp != 1 {
		t.Fatalf("persisted stats=%+v", runeStats)
	}
}
