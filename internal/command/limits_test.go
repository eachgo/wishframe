package command

import (
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// TestHistoryWindowEvictsOldest 长会话里历史快照不会无限增长（B-02）。
func TestHistoryWindowEvictsOldest(t *testing.T) {
	bus := newOpBus(t)
	// 提交远超上限的事务。
	n := HistoryLimit + 40
	for i := 0; i < n; i++ {
		mustApply(t, bus, Transaction{Author: document.AuthorHuman,
			Summary: "rename",
			Ops: []Op{{Type: OpRename, PageID: "p_main", NodeID: "n_text",
				Name: "kpi" + itoa(i)}},
		})
	}

	oldest, current := bus.RetainedRange()
	if current != int64(n) {
		t.Fatalf("current revision = %d, want %d", current, n)
	}
	if current-oldest+1 > HistoryLimit {
		t.Fatalf("retained %d revisions, want ≤ %d", current-oldest+1, HistoryLimit)
	}
	// 保留窗口内的增量读取照常。
	if _, err := bus.DiffSince(current - 1); err != nil {
		t.Fatalf("diff within the window failed: %v", err)
	}
	// 太旧的读数明确报"落后于保留窗口"，让调用方回退全量。
	if _, err := bus.DiffSince(0); err == nil {
		t.Fatal("a revision older than the window was served")
	} else if !contains(err.Error(), "older than the oldest retained") {
		t.Fatalf("error = %q", err)
	}
}

// TestStackLimitCapsUndoDepth 撤销栈同样有上限，且不影响最近的操作。
func TestStackLimitCapsUndoDepth(t *testing.T) {
	bus := newOpBus(t)
	n := StackLimit + 25
	for i := 0; i < n; i++ {
		mustApply(t, bus, Transaction{Author: document.AuthorHuman, Summary: "rename",
			Ops: []Op{{Type: OpRename, PageID: "p_main", NodeID: "n_text", Name: "k" + itoa(i)}}})
	}
	// 最近一步一定能撤销。
	if _, err := bus.Undo(); err != nil {
		t.Fatalf("undo right after the cap: %v", err)
	}
	// 一路撤到底：最多 StackLimit 步。
	steps := 0
	for {
		if _, err := bus.Undo(); err != nil {
			break
		}
		steps++
		if steps > StackLimit+5 {
			t.Fatalf("undo stack grew past the limit (%d steps)", steps)
		}
	}
	if steps < StackLimit-5 {
		t.Fatalf("only %d undo steps available, want about %d", steps, StackLimit)
	}
}

// itoa 是 strconv.Itoa 的小包装（避免为一行再加 import）。
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// contains 是 strings.Contains 的小包装。
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
