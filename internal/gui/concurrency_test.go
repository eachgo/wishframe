package gui

import (
	"sync"
	"testing"
	"time"

	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// TestApplyWaitsForDocumentSwap 在途编辑必须等"换总线"完成（B-02）。
//
// 用一个确定性的时序验证：先按 Open/Reset 的方式拿住 replaceMu，再发起一次
// 检查器编辑——它必须阻塞；放开之后才落地。旧实现不持这把锁，事务会提交到
// 正在被替换的旧总线上，然后返回"成功"。
func TestApplyWaitsForDocumentSwap(t *testing.T) {
	c := NewController(NewDefaultDocument(), storage.NewJSONFileStore())
	page, _ := c.Page()
	rootID := page.Root.ID

	// 模拟 replaceDocument 已经拿到锁、正在换总线。
	c.replaceMu.Lock()
	done := make(chan error, 1)
	go func() {
		done <- func() error {
			c.Select(rootID)
			_, err := c.RenameSelected("renamed_during_swap")
			return err
		}()
	}()

	select {
	case err := <-done:
		t.Fatalf("the edit ran while the document was being swapped (err=%v)", err)
	case <-time.After(80 * time.Millisecond):
		// 期望：被 replaceMu 挡住。
	}
	c.replaceMu.Unlock()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the edit failed after the swap: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the edit never resumed after the swap")
	}

	// 编辑落到当前文档里（而不是某个被丢弃的旧总线）。
	node, ok := mustPage(t, c).FindNode(rootID)
	if !ok || node.Name != "renamed_during_swap" {
		t.Fatalf("the edit landed elsewhere: %+v", node)
	}
}

// TestApplyAndOpenStress 并发 Open 与编辑不会死锁，收敛后仍可正常编辑。
func TestApplyAndOpenStress(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/race.wishframe.json"
	if err := storage.NewJSONFileStore().Save(path, NewDefaultDocument()); err != nil {
		t.Fatal(err)
	}
	c := NewController(NewDefaultDocument(), storage.NewJSONFileStore())
	if err := c.Open(path); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 25; i++ {
			if err := c.Open(path); err != nil {
				t.Errorf("open: %v", err)
				return
			}
		}
		close(stop)
	}()
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			page, ok := c.Page()
			if !ok || page.Root == nil {
				continue
			}
			// 换文档期间找不到节点是允许的；不允许的是卡死或数据竞争。
			_, _ = c.Bus().Apply(command.Transaction{
				Author: document.AuthorHuman, Summary: "rename",
				Ops: []command.Op{{Type: command.OpRename, PageID: page.ID,
					NodeID: page.Root.ID, Name: "storm_root"}},
			})
		}
	}()
	wg.Wait()

	// 收敛后仍可编辑。
	page, _ := c.Page()
	if _, err := c.Bus().Apply(command.Transaction{
		Author: document.AuthorHuman, Summary: "final",
		Ops: []command.Op{{Type: command.OpRename, PageID: page.ID,
			NodeID: page.Root.ID, Name: "final_root"}},
	}); err != nil {
		t.Fatalf("editing after the storm: %v", err)
	}
}

// TestAgentPauseWaitsForInFlightWrite 暂停会等在途写入结束（B-02 的 TOCTOU）。
func TestAgentPauseWaitsForInFlightWrite(t *testing.T) {
	c := NewDefaultController(storage.NewJSONFileStore())

	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		done <- c.WithAgentWrite(func() error {
			close(started)
			<-release // 卡在"提交中"
			return nil
		})
	}()
	<-started

	paused := make(chan struct{})
	go func() {
		c.SetAgentPaused(true)
		close(paused)
	}()

	// 暂停必须被挡住：此时控制器的暂停开关还没翻。
	select {
	case <-paused:
		t.Fatal("SetAgentPaused returned while a write was still in flight")
	default:
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("in-flight write: %v", err)
	}
	<-paused
	if !c.AgentPaused() {
		t.Fatal("the pause was lost")
	}
	// 之后的写入被拒。
	if err := c.WithAgentWrite(func() error { return nil }); err == nil {
		t.Fatal("a write slipped through after the pause")
	}
}
