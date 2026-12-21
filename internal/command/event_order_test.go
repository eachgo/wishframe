package command

import (
	"sync"
	"testing"

	"github.com/eachgo/wishframe/internal/document"
)

// newOrderBus 造一份带一页一根的干净文档供并发提交用。
func newOrderBus() *Bus {
	doc := document.NewDocument("order")
	doc.Pages = []document.Page{{
		ID: "p_main", Name: "main", Viewport: document.Viewport{W: 800, H: 600},
		Root: &document.Node{ID: "n_root", Name: "root", Kind: document.KindContainer,
			Rect: document.Rect{W: 800, H: 600}},
	}}
	return NewBus(doc)
}

// TestEventsDispatchInRevisionOrder 并发提交时订阅者收到的 revision 必须严格
// 递增：GUI 依赖事件顺序（先旧后新），乱序会让界面闪回到中间状态。
func TestEventsDispatchInRevisionOrder(t *testing.T) {
	bus := newOrderBus()
	var mu sync.Mutex
	var seen []int64
	bus.Subscribe(func(ev Event) {
		mu.Lock()
		seen = append(seen, ev.Revision)
		mu.Unlock()
	})

	const n = 40
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// 每个提交加一个节点，彼此不冲突。
			_, err := bus.Apply(Transaction{
				Author:  document.AuthorAgent,
				Summary: "add",
				Ops: []Op{{Type: OpAddNode, PageID: "p_main", ParentID: "n_root", Node: &document.Node{
					ID:   "n_" + string(rune('a'+i%26)) + string(rune('a'+i/26)),
					Name: "w" + string(rune('a'+i%26)) + string(rune('a'+i/26)),
					Kind: document.KindButton, Rect: document.Rect{X: float64(i) * 10, Y: 0, W: 80, H: 30},
				}}},
			})
			if err != nil {
				t.Errorf("apply %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != n {
		t.Fatalf("events = %d, want %d", len(seen), n)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] <= seen[i-1] {
			t.Fatalf("revisions not strictly increasing: %v", seen)
		}
	}
}

// TestSubscriberReentersBusNoDeadlock 回调里再读总线不能自锁，也不能把后续
// 事件卡住（派发期间不持有 b.mu）。
func TestSubscriberReentersBusNoDeadlock(t *testing.T) {
	bus := newOrderBus()
	done := make(chan int64, 4)
	bus.Subscribe(func(ev Event) {
		prev := bus.Revision()
		done <- prev // 读一下当前 revision（若持锁会死锁）
	})
	for i := 0; i < 3; i++ {
		if _, err := bus.Apply(Transaction{
			Author: document.AuthorAgent, Summary: "add",
			Ops: []Op{{Type: OpAddNode, PageID: "p_main", ParentID: "n_root", Node: &document.Node{
				ID: "n_x" + string(rune('a'+i)), Name: "x" + string(rune('a'+i)),
				Kind: document.KindButton, Rect: document.Rect{X: float64(i) * 10, W: 80, H: 30},
			}}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		if got := <-done; got == 0 {
			t.Fatalf("revision inside subscriber = %d", got)
		}
	}
}
