package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/eachgo/wishframe/internal/bridge"
	"github.com/eachgo/wishframe/internal/command"
	"github.com/eachgo/wishframe/internal/document"
	"github.com/eachgo/wishframe/internal/storage"
)

// ── 夹具 ────────────────────────────────────────────────────────────────────

// fixtureDocument 构造一份两页的桌面线框文档。
func fixtureDocument(t *testing.T) *document.Document {
	t.Helper()
	doc := document.NewDocument("CLI Fixture")
	doc.Revision = 3
	doc.Pages = []document.Page{
		{
			ID: "p_main", Name: "main_window", Viewport: document.Viewport{W: 1280, H: 800},
			Root: &document.Node{
				ID: "n_root", Name: "window_root", Kind: document.KindContainer,
				Rect: document.Rect{W: 1280, H: 800},
				Children: []*document.Node{
					{
						ID: "n_tb", Name: "top_toolbar", Kind: document.KindToolbar,
						Rect:  document.Rect{X: 0, Y: 0, W: 1280, H: 44},
						Props: &document.NodeProps{Items: []string{"Open", "Save"}},
					},
					{
						ID: "n_tree", Name: "sidebar_tree", Kind: document.KindTree,
						Rect: document.Rect{X: 0, Y: 44, W: 320, H: 712},
					},
				},
			},
		},
		{
			ID: "p_dlg", Name: "settings_dialog", Viewport: document.Viewport{W: 480, H: 320},
			Root: &document.Node{
				ID: "n_dlg", Name: "dialog_root", Kind: document.KindModal,
				Rect: document.Rect{W: 480, H: 320},
			},
		},
	}
	doc.Annotations = []document.Annotation{{
		ID: "a_0001", Author: document.AuthorHuman, Kind: document.AnnotationBehavior,
		Body: "双击直接改名", Status: document.StatusOpen,
		Target: document.AnnotationTarget{NodeID: "n_tree", PageID: "p_main"},
	}}
	if err := doc.Validate(); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
	return doc
}

// writeFixture 把夹具写成磁盘文件，返回路径。
func writeFixture(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "fixture.wishframe.json")
	if err := storage.NewJSONFileStore().Save(path, fixtureDocument(t)); err != nil {
		t.Fatalf("save fixture: %v", err)
	}
	return path
}

// testBackend 是 Live 模式下的 GUI 替身：一份内存文档 + 真实 JSON 存储。
type testBackend struct {
	mu    sync.Mutex
	bus   *command.Bus
	path  string
	store storage.Store
	saved int
}

func newTestBackend(t *testing.T, dir string) *testBackend {
	t.Helper()
	return &testBackend{
		bus:   command.NewBus(fixtureDocument(t)),
		path:  filepath.Join(dir, "fixture.wishframe.json"),
		store: storage.NewJSONFileStore(),
	}
}

func (b *testBackend) Bus() *command.Bus { return b.bus }

func (b *testBackend) FilePath() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.path
}

func (b *testBackend) Save(path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if path == "" {
		path = b.path
	}
	if err := b.store.Save(path, b.bus.Document()); err != nil {
		return err
	}
	b.path = path
	b.saved++
	return nil
}

// run 执行一次 CLI 调用，返回退出码与输出。
func run(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := RunWith(args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

// decodeJSON 解析 CLI 的紧凑 JSON 输出。
func decodeJSON[T any](t *testing.T, out string) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %q: %v", strings.TrimSpace(out), err)
	}
	return v
}

// startLiveBridge 起一个真的本地 Bridge，返回它的发现文件路径。
func startLiveBridge(t *testing.T, backend bridge.Backend) (string, *bridge.Server) {
	t.Helper()
	dir := t.TempDir()
	srv, err := bridge.Start(backend, dir)
	if err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv.DiscoveryPath(), srv
}

// ── 参数解析 ────────────────────────────────────────────────────────────────

func TestSplitArgs(t *testing.T) {
	opts, err := splitArgs([]string{"--file", "a.wishframe.json", "--headless", "tree", "--page", "p_main"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.file != "a.wishframe.json" || !opts.headless || opts.cmd != "tree" {
		t.Fatalf("opts = %+v", opts)
	}
	if len(opts.rest) != 2 || opts.rest[0] != "--page" {
		t.Fatalf("rest = %v", opts.rest)
	}

	// --flag=value 形式。
	opts, err = splitArgs([]string{"--bridge=/tmp/d.json", "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.bridgePath != "/tmp/d.json" || opts.cmd != "ping" {
		t.Fatalf("opts = %+v", opts)
	}

	// 全局选项写在子命令之后也要生效：`wf mcp --file x` 是人们（和照着
	// 示例拼命令的智能体）最自然的写法，以前会被静默忽略、转身去找在线 GUI。
	opts, err = splitArgs([]string{"tree", "--file", "x.json"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.cmd != "tree" || opts.file != "x.json" {
		t.Fatalf("late --file was dropped: %+v", opts)
	}
	if len(opts.rest) != 0 {
		t.Fatalf("late globals must not leak into the subcommand args: %v", opts.rest)
	}

	// 子命令自己的选项不受影响，前后混写也对。
	opts, err = splitArgs([]string{"tree", "--page", "p_main", "--file", "y.json", "--depth", "2"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.file != "y.json" || len(opts.rest) != 4 ||
		opts.rest[0] != "--page" || opts.rest[2] != "--depth" {
		t.Fatalf("mixed order broke the subcommand args: %+v / %v", opts, opts.rest)
	}

	// --flag=value 形式的后置全局选项同样有效。
	opts, err = splitArgs([]string{"mcp", "--file=z.wfp", "--headless"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.file != "z.wfp" || !opts.headless || opts.cmd != "mcp" || len(opts.rest) != 0 {
		t.Fatalf("opts = %+v", opts)
	}

	if _, err := splitArgs([]string{"--nope"}); err == nil {
		t.Fatal("unknown global flag must fail")
	}
	if _, err := splitArgs([]string{"--file"}); err == nil {
		t.Fatal("missing flag value must fail")
	}
	if _, err := splitArgs([]string{"--headless=1"}); err == nil {
		t.Fatal("--headless with a value must fail")
	}
}

func TestHelpAndUsage(t *testing.T) {
	code, out, _ := run(t, "", "--help")
	if code != ExitOK || !strings.Contains(out, "wf — 愿型") {
		t.Fatalf("help code = %d out = %q", code, out)
	}
	code, _, _ = run(t, "", "help")
	if code != ExitOK {
		t.Fatalf("help command code = %d", code)
	}
	// 无参数时把帮助写到 stdout，并以用法错误退出。
	code, out, _ = run(t, "")
	if code != ExitUsage || !strings.Contains(out, "wf — 愿型") {
		t.Fatalf("no-args code = %d stdout = %q", code, out)
	}
	if code, _, errOut := run(t, "", "nope"); code != ExitUsage || !strings.Contains(errOut, "未知子命令") {
		t.Fatalf("unknown command: code = %d err = %q", code, errOut)
	}
}

func TestParseOps(t *testing.T) {
	ops, err := parseOps([]byte(`[{"type":"rename","node_id":"n1","name":"x"}]`))
	if err != nil || len(ops) != 1 || ops[0].Name != "x" {
		t.Fatalf("ops = %+v err = %v", ops, err)
	}
	ops, err = parseOps([]byte(`{"ops":[{"type":"delete_node","node_id":"n1"}]}`))
	if err != nil || len(ops) != 1 || ops[0].Type != command.OpDeleteNode {
		t.Fatalf("wrapped ops = %+v err = %v", ops, err)
	}
	if _, err := parseOps([]byte(`not json`)); err == nil {
		t.Fatal("invalid json must fail")
	}
}

// ── 无头模式 ────────────────────────────────────────────────────────────────

func TestHeadlessReadCommands(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	code, out, errOut := run(t, "", "--file", path, "--headless", "summary")
	if code != ExitOK {
		t.Fatalf("summary code = %d err = %q", code, errOut)
	}
	sum := decodeJSON[document.Summary](t, out)
	if sum.PageCount != 2 || sum.OpenAnnotationCount != 1 || sum.Revision != 3 {
		t.Fatalf("summary = %+v", sum)
	}

	code, out, errOut = run(t, "", "--file", path, "--headless", "tree", "--page", "settings_dialog")
	if code != ExitOK {
		t.Fatalf("tree code = %d err = %q", code, errOut)
	}
	tree := decodeJSON[document.TreeNode](t, out)
	if tree.ID != "n_dlg" {
		t.Fatalf("tree = %+v", tree)
	}

	code, out, errOut = run(t, "", "--file", path, "--headless", "inspect", "sidebar_tree")
	if code != ExitOK {
		t.Fatalf("inspect code = %d err = %q", code, errOut)
	}
	ins := decodeJSON[bridge.InspectResult](t, out)
	if ins.NodeID != "n_tree" || ins.ParentID != "n_root" {
		t.Fatalf("inspect = %+v", ins)
	}
	if len(ins.Annotations) != 1 {
		t.Fatalf("annotations = %+v", ins.Annotations)
	}

	// 不存在的节点：非零退出码，错误写 stderr。
	code, out, errOut = run(t, "", "--file", path, "--headless", "inspect", "ghost")
	if code != ExitError || out != "" || !strings.Contains(errOut, "unknown node") {
		t.Fatalf("ghost: code = %d out = %q err = %q", code, out, errOut)
	}
}

func TestHeadlessPatchWritesThroughAtomically(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	ops := `[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"outline_tree"},` +
		`{"type":"update_props","page_id":"p_main","node_id":"n_tree","props":{"label":"Pages"}}]`
	code, out, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "rename the tree")
	if code != ExitOK {
		t.Fatalf("patch code = %d err = %q", code, errOut)
	}
	ev := decodeJSON[command.Event](t, out)
	if ev.Author != document.AuthorAgent {
		t.Fatalf("author = %q, want agent", ev.Author)
	}
	if ev.Revision != 4 {
		t.Fatalf("revision = %d, want 4", ev.Revision)
	}
	if len(ev.ChangedNodeIDs) != 1 || ev.ChangedNodeIDs[0] != "n_tree" {
		t.Fatalf("changed = %v", ev.ChangedNodeIDs)
	}

	// 磁盘上的文件必须已经跟着变了，并且能重新通过校验。
	reloaded, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Revision != 4 {
		t.Fatalf("revision on disk = %d, want 4", reloaded.Revision)
	}
	node, ok := reloaded.FindNodeByID("p_main", "n_tree")
	if !ok {
		t.Fatal("node vanished")
	}
	if node.Name != "outline_tree" || node.Props == nil || node.Props.Label != "Pages" {
		t.Fatalf("node = %+v", node)
	}
	if after, _ := os.ReadFile(path); bytes.Equal(before, after) {
		t.Fatal("file bytes unchanged after a successful patch")
	}

	// --ops-file 走的是同一条路径。
	opsPath := filepath.Join(dir, "ops.json")
	if err := os.WriteFile(opsPath, []byte(`{"ops":[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"tree_v2"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, "", "--file", path, "--headless", "patch",
		"--summary", "second rename", "--ops-file", opsPath)
	if code != ExitOK {
		t.Fatalf("patch --ops-file code = %d err = %q", code, errOut)
	}
	if ev := decodeJSON[command.Event](t, out); ev.Revision != 5 {
		t.Fatalf("revision = %d, want 5", ev.Revision)
	}
}

func TestHeadlessPatchRollbackLeavesFileIntact(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// 第二个 op 改名撞车：整批回滚，磁盘文件必须一个字节都不变。
	ops := `[{"type":"move_resize","page_id":"p_main","node_id":"n_tree","rect":{"x":9,"y":9,"w":100,"h":100}},` +
		`{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"top_toolbar"}]`
	code, out, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "doomed")
	if code != ExitError {
		t.Fatalf("code = %d, want %d", code, ExitError)
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty on failure", out)
	}
	if !strings.Contains(errOut, "rolled back") {
		t.Fatalf("stderr = %q", errOut)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a rolled back patch must not touch the file")
	}
	if _, err := storage.NewJSONFileStore().Load(path); err != nil {
		t.Fatalf("file is no longer valid: %v", err)
	}
}

func TestPatchValidation(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	if code, _, errOut := run(t, `[]`, "--file", path, "--headless", "patch", "--summary", "x"); code != ExitUsage {
		t.Fatalf("empty ops: code = %d err = %q", code, errOut)
	}
	if code, _, errOut := run(t, `[{"type":"rename","node_id":"n_tree","name":"x"}]`,
		"--file", path, "--headless", "patch"); code != ExitUsage {
		t.Fatalf("missing summary: code = %d err = %q", code, errOut)
	}
	if code, _, errOut := run(t, "  ", "--file", path, "--headless", "patch", "--summary", "x"); code != ExitUsage {
		t.Fatalf("empty stdin: code = %d err = %q", code, errOut)
	}
	if code, _, errOut := run(t, `{"broken"`, "--file", path, "--headless", "patch", "--summary", "x"); code != ExitError {
		t.Fatalf("bad json: code = %d err = %q", code, errOut)
	}
}

func TestHeadlessSaveAndDiff(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	target := filepath.Join(dir, "copy.wishframe.json")

	code, out, errOut := run(t, "", "--file", path, "--headless", "save", "--path", target)
	if code != ExitOK {
		t.Fatalf("save code = %d err = %q", code, errOut)
	}
	saved := decodeJSON[bridge.SaveResult](t, out)
	if saved.Path != target || saved.Revision != 3 {
		t.Fatalf("saved = %+v", saved)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("saved file missing: %v", err)
	}

	// 刚启动的无头进程没有历史快照：从当前修订开始读应当得到空 diff。
	code, out, errOut = run(t, "", "--file", path, "--headless", "diff", "--since", "3")
	if code != ExitOK {
		t.Fatalf("diff code = %d err = %q", code, errOut)
	}
	if diff := decodeJSON[document.DocumentDiff](t, out); !diff.IsEmpty() {
		t.Fatalf("diff = %+v, want empty", diff)
	}
	// 更早的修订不在保留窗口内：明确报错而不是给出错误答案。
	code, _, errOut = run(t, "", "--file", path, "--headless", "diff", "--since", "0")
	if code != ExitError || !strings.Contains(errOut, "oldest retained") {
		t.Fatalf("old diff: code = %d err = %q", code, errOut)
	}
}

func TestHeadlessRequiresFile(t *testing.T) {
	code, _, errOut := run(t, "", "--headless", "summary")
	if code != ExitError || !strings.Contains(errOut, "--file") {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	// 目录里没有 GUI、也没有 --file。
	t.Chdir(t.TempDir())
	code, _, errOut = run(t, "", "summary")
	if code != ExitError || !strings.Contains(errOut, "在线 GUI") {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
}

// ── Live 模式 ───────────────────────────────────────────────────────────────

func TestLiveModeCommands(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	discPath, _ := startLiveBridge(t, backend)

	code, out, errOut := run(t, "", "--bridge", discPath, "ping")
	if code != ExitOK {
		t.Fatalf("ping code = %d err = %q", code, errOut)
	}
	ping := decodeJSON[bridge.PingResult](t, out)
	if ping.Revision != 3 || ping.FilePath != backend.FilePath() {
		t.Fatalf("ping = %+v", ping)
	}

	code, out, errOut = run(t, "", "--bridge", discPath, "summary")
	if code != ExitOK {
		t.Fatalf("summary code = %d err = %q", code, errOut)
	}
	if sum := decodeJSON[document.Summary](t, out); sum.OpenAnnotationCount != 1 {
		t.Fatalf("summary = %+v", sum)
	}

	code, out, errOut = run(t, "", "--bridge", discPath, "tree")
	if code != ExitOK {
		t.Fatalf("tree code = %d err = %q", code, errOut)
	}
	if tree := decodeJSON[document.TreeNode](t, out); tree.ID != "n_root" {
		t.Fatalf("tree = %+v", tree)
	}

	code, out, errOut = run(t, "", "--bridge", discPath, "inspect", "n_tb")
	if code != ExitOK {
		t.Fatalf("inspect code = %d err = %q", code, errOut)
	}
	if ins := decodeJSON[bridge.InspectResult](t, out); ins.NodeID != "n_tb" {
		t.Fatalf("inspect = %+v", ins)
	}

	// 智能体改画布：Live 模式下事务直接落在 GUI 的内存文档里。
	ops := `[{"type":"move_resize","page_id":"p_main","node_id":"n_tb","rect":{"x":0,"y":0,"w":1280,"h":52}}]`
	code, out, errOut = run(t, ops, "--bridge", discPath, "patch", "--summary", "taller toolbar")
	if code != ExitOK {
		t.Fatalf("patch code = %d err = %q", code, errOut)
	}
	ev := decodeJSON[command.Event](t, out)
	if ev.Revision != 4 || ev.Author != document.AuthorAgent {
		t.Fatalf("event = %+v", ev)
	}
	node, _ := backend.bus.Document().FindNodeByID("p_main", "n_tb")
	if node.Rect.H != 52 {
		t.Fatalf("toolbar height = %g, want 52 (live edit not applied)", node.Rect.H)
	}

	// 增量读取看得见刚才那次修改。
	code, out, errOut = run(t, "", "--bridge", discPath, "diff", "--since", "3")
	if code != ExitOK {
		t.Fatalf("diff code = %d err = %q", code, errOut)
	}
	diff := decodeJSON[document.DocumentDiff](t, out)
	if len(diff.ChangedNodes) != 1 || !diff.ChangedNodes[0].Resized {
		t.Fatalf("diff = %+v", diff)
	}
}

func TestLiveModeDiscoveryInWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	startLiveBridge(t, backend)
	// 发现文件写在自己的目录里；把工作目录切过去即可自动发现。
	discDir := t.TempDir()
	startLiveBridgeAt(t, backend, discDir)
	t.Chdir(discDir)

	code, out, errOut := run(t, "", "summary")
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	if sum := decodeJSON[document.Summary](t, out); sum.PageCount != 2 {
		t.Fatalf("summary = %+v", sum)
	}
}

func startLiveBridgeAt(t *testing.T, backend bridge.Backend, dir string) *bridge.Server {
	t.Helper()
	srv, err := bridge.Start(backend, dir)
	if err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

// TestLiveModeFallsBackWhenGUIBusyWithAnotherFile GUI 正在编辑别的文件时，
// 带 --file 的调用必须改走无头模式，不能悄悄改错文档。
func TestLiveModeFallsBackWhenGUIBusyWithAnotherFile(t *testing.T) {
	guiDir := t.TempDir()
	backend := newTestBackend(t, guiDir)
	discPath, _ := startLiveBridge(t, backend)

	otherPath := writeFixture(t, t.TempDir())
	code, out, errOut := run(t, "", "--bridge", discPath, "--file", otherPath, "summary")
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	if !strings.Contains(errOut, "改用无头模式") {
		t.Fatalf("stderr = %q, want a fallback note", errOut)
	}
	// 无头模式读到的是 otherPath 自己的内容。
	if sum := decodeJSON[document.Summary](t, out); sum.Title != "CLI Fixture" {
		t.Fatalf("summary = %+v", sum)
	}

	// 同一个文件则继续走 Live：patch 生效在 GUI 的内存文档里。
	code, out, errOut = run(t, `[{"type":"rename","node_id":"n_tree","page_id":"p_main","name":"live_tree"}]`,
		"--bridge", discPath, "--file", backend.FilePath(), "patch", "--summary", "live rename")
	if code != ExitOK {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
	node, _ := backend.bus.Document().FindNodeByID("p_main", "n_tree")
	if node.Name != "live_tree" {
		t.Fatalf("name = %q, want live_tree", node.Name)
	}
}

func TestLiveModeRejectsWrongToken(t *testing.T) {
	dir := t.TempDir()
	backend := newTestBackend(t, dir)
	srv, err := bridge.Start(backend, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()

	// 伪造一份 token 不对的发现文件。
	badPath := filepath.Join(dir, "bad.json")
	disc := srv.Discovery()
	disc.Token = strings.Repeat("0", 64)
	if _, err := bridge.WriteDiscovery(dir, disc); err != nil {
		t.Fatal(err)
	}
	d, err := bridge.ReadDiscovery(bridge.DiscoveryPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.WriteDiscovery(filepath.Dir(badPath), d); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(bridge.DiscoveryPath(dir), badPath); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := run(t, "", "--bridge", badPath, "ping")
	if code != ExitError || !strings.Contains(errOut, "认证") {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
}

func TestPingNeedsLiveGUI(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	code, _, errOut := run(t, "", "--file", path, "ping")
	if code != ExitError || !strings.Contains(errOut, "在线 GUI") {
		t.Fatalf("code = %d err = %q", code, errOut)
	}
}

// TestOutputIsCompactJSON 输出必须是一行紧凑 JSON，方便 Agent 直接消费。
func TestOutputIsCompactJSON(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)
	_, out, _ := run(t, "", "--file", path, "--headless", "summary")
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("output = %q, want exactly one trailing newline", out)
	}
	if strings.Contains(out, ": ") || strings.Contains(out, ", ") {
		t.Fatalf("output is not compact: %q", out)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("output is not valid JSON: %q", out)
	}
}

// ── MCP ─────────────────────────────────────────────────────────────────────

// TestMCPSubcommandHeadless wf mcp 把 stdio 变成 MCP 端点：只有带 id 的请求
// 会得到回帧，patch 走完 MCP 之后就原子写回磁盘。
func TestMCPSubcommandHeadless(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	stdin := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"wishframe_summary","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"wishframe_patch","arguments":{"summary":"mcp rename","ops":[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"mcp_tree"}]}}}`,
	}, "\n") + "\n"

	code, out, errOut := run(t, stdin, "--file", path, "--headless", "mcp")
	if code != ExitOK {
		t.Fatalf("mcp code = %d err = %q", code, errOut)
	}

	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 {
		t.Fatalf("frames = %d, want 4 (one per request with an id): %q", len(lines), out)
	}
	for i, line := range lines {
		var frame map[string]any
		if err := json.Unmarshal([]byte(line), &frame); err != nil {
			t.Fatalf("frame %d is not JSON: %q", i, line)
		}
		if frame["jsonrpc"] != "2.0" {
			t.Fatalf("frame %d = %v", i, frame)
		}
	}

	// 事务经由 MCP 提交后必须已经落盘。
	reloaded, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	node, ok := reloaded.FindNodeByID("p_main", "n_tree")
	if !ok || node.Name != "mcp_tree" {
		t.Fatalf("node = %+v, want the MCP rename on disk", node)
	}
	if reloaded.Revision != 4 {
		t.Fatalf("revision = %d, want 4", reloaded.Revision)
	}
}

// TestMCPRequiresTransport 既没 GUI 也没 --file 时，wf mcp 明确报错而不是静默挂起。
func TestMCPRequiresTransport(t *testing.T) {
	t.Chdir(t.TempDir())
	code, out, errOut := run(t, "", "mcp")
	if code != ExitError || out != "" {
		t.Fatalf("code = %d out = %q", code, out)
	}
	if !strings.Contains(errOut, "在线 GUI") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// ── pack / unpack ──────────────────────────────────────────────────────────

// TestPackUnpackRoundTrip 单文件 JSON ⇄ ZIP 归档无损互转，且不依赖 GUI。
func TestPackUnpackRoundTrip(t *testing.T) {
	dir := t.TempDir()
	jsonPath := writeFixture(t, dir)
	archivePath := filepath.Join(dir, "packed.wishframe")
	backPath := filepath.Join(dir, "unpacked.wishframe.json")

	// pack
	code, out, errOut := run(t, "", "pack", jsonPath, archivePath)
	if code != ExitOK {
		t.Fatalf("pack code = %d err = %q", code, errOut)
	}
	var packed packResult
	if err := json.Unmarshal([]byte(out), &packed); err != nil {
		t.Fatal(err)
	}
	if packed.Format != "zip" || packed.Pages != 2 || packed.Revision != 3 {
		t.Fatalf("pack result = %+v", packed)
	}
	if packed.Bytes <= 0 {
		t.Fatalf("pack size = %d", packed.Bytes)
	}
	if _, err := os.Stat(archivePath); err != nil {
		t.Fatalf("archive missing: %v", err)
	}

	// unpack 回到单文件
	code, out, errOut = run(t, "", "unpack", archivePath, backPath)
	if code != ExitOK {
		t.Fatalf("unpack code = %d err = %q", code, errOut)
	}
	var unpacked packResult
	if err := json.Unmarshal([]byte(out), &unpacked); err != nil {
		t.Fatal(err)
	}
	if unpacked.Format != "json" || unpacked.Pages != 2 {
		t.Fatalf("unpack result = %+v", unpacked)
	}

	// 三次往返之后内容必须一致。
	original, err := storage.OpenStore(jsonPath).Load(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	roundTripped, err := storage.OpenStore(backPath).Load(backPath)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(original)
	b, _ := json.Marshal(roundTripped)
	if string(a) != string(b) {
		t.Fatalf("round trip mismatch:\n%s\n%s", a, b)
	}
}

// TestPackValidation 参数与扩展名错误必须是用法错误（退出码 2）。
func TestPackValidation(t *testing.T) {
	dir := t.TempDir()
	jsonPath := writeFixture(t, dir)

	cases := [][]string{
		{"pack", jsonPath}, // 少一个参数
		{"pack", jsonPath, filepath.Join(dir, "x.json")},  // 目标不是 .wishframe
		{"unpack", jsonPath, filepath.Join(dir, "x.txt")}, // 目标不是 .json
		{"pack", jsonPath, jsonPath},                      // 源与目标相同
	}
	for _, args := range cases {
		if code, _, errOut := run(t, "", args...); code != ExitUsage {
			t.Fatalf("%v: code = %d err = %q", args, code, errOut)
		}
	}

	// 源文件不存在 → 运行错误（1）。
	if code, _, errOut := run(t, "", "pack", filepath.Join(dir, "nope.json"),
		filepath.Join(dir, "x.wishframe")); code != ExitError {
		t.Fatalf("missing source: code = %d err = %q", code, errOut)
	}
}

// TestHeadlessOpensArchive 无头模式可以直接打开 ZIP 归档，
// 并且 patch 之后仍然写回归档。
func TestHeadlessOpensArchive(t *testing.T) {
	dir := t.TempDir()
	jsonPath := writeFixture(t, dir)
	archivePath := filepath.Join(dir, "doc.wishframe")
	if code, _, errOut := run(t, "", "pack", jsonPath, archivePath); code != ExitOK {
		t.Fatalf("pack code = %d err = %q", code, errOut)
	}

	code, out, errOut := run(t, "", "--file", archivePath, "--headless", "summary")
	if code != ExitOK {
		t.Fatalf("summary code = %d err = %q", code, errOut)
	}
	if sum := decodeJSON[document.Summary](t, out); sum.PageCount != 2 {
		t.Fatalf("summary = %+v", sum)
	}

	// 在归档上改一次名，事务成功后应当写回归档本身。
	ops := `[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"zip_tree"}]`
	code, _, errOut = run(t, ops, "--file", archivePath, "--headless", "patch", "--summary", "rename in archive")
	if code != ExitOK {
		t.Fatalf("patch code = %d err = %q", code, errOut)
	}
	reloaded, err := storage.NewZipStore().Load(archivePath)
	if err != nil {
		t.Fatalf("reload archive: %v", err)
	}
	if node, ok := reloaded.FindNodeByID("p_main", "n_tree"); !ok || node.Name != "zip_tree" {
		t.Fatalf("archive node = %+v", node)
	}
	if reloaded.Revision != 4 {
		t.Fatalf("revision = %d, want 4", reloaded.Revision)
	}
}

// ── M4：placement 与新的布局字段经由 CLI ────────────────────────────────────

func TestCLIPatchPlacementAndReadBack(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	ops := `[{"type":"update_props","page_id":"p_main","node_id":"n_tree",` +
		`"placement":{"position":"overlay","anchor":"bottom-center","w_mode":"percent","w_pct":80,"offset_y":-12}}]`
	code, out, errOut := run(t, ops, "--file", path, "--headless", "patch", "--summary", "dock the tree")
	if code != ExitOK {
		t.Fatalf("patch code = %d err = %q", code, errOut)
	}
	var ev command.Event
	if err := json.Unmarshal([]byte(out), &ev); err != nil {
		t.Fatal(err)
	}
	if len(ev.Diff.ChangedNodes) != 1 || !ev.Diff.ChangedNodes[0].PlacementChanged {
		t.Fatalf("changed = %+v", ev.Diff.ChangedNodes)
	}

	code, out, errOut = run(t, "", "--file", path, "--headless", "inspect", "n_tree")
	if code != ExitOK {
		t.Fatalf("inspect code = %d err = %q", code, errOut)
	}
	ins := decodeJSON[bridge.InspectResult](t, out)
	if ins.Placement == nil || ins.Placement.Anchor != document.AnchorBottomCenter {
		t.Fatalf("placement = %+v", ins.Placement)
	}
	if ins.ComputedRect == nil {
		t.Fatal("computed_rect missing after placement")
	}

	// 清空定位，落盘后也要保持一致。
	clear := `[{"type":"update_props","page_id":"p_main","node_id":"n_tree","clear_placement":true}]`
	if code, _, errOut := run(t, clear, "--file", path, "--headless", "patch", "--summary", "undock"); code != ExitOK {
		t.Fatalf("clear code = %d err = %q", code, errOut)
	}
	reloaded, err := storage.NewJSONFileStore().Load(path)
	if err != nil {
		t.Fatal(err)
	}
	node, _ := reloaded.FindNodeByID("p_main", "n_tree")
	if node.Placement != nil {
		t.Fatalf("placement persisted: %+v", node.Placement)
	}
}

// TestMCPAcceptsLateFileFlag `wf mcp --file x`（MCP 配置里最常见的写法）必须
// 真的进入无头模式，否则智能体拿到的是一句"没有可用的在线 GUI"。
func TestMCPAcceptsLateFileFlag(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	frames := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"wishframe_summary","arguments":{}}}` + "\n"

	// --file 放在子命令之后：与放在前面必须完全等价。
	lateCode, late, lateErr := run(t, frames, "mcp", "--file", path)
	earlyCode, early, earlyErr := run(t, frames, "--file", path, "mcp")
	if lateCode != ExitOK {
		t.Fatalf("wf mcp --file: exit %d, stderr %q", lateCode, lateErr)
	}
	if earlyCode != ExitOK {
		t.Fatalf("wf --file … mcp: exit %d, stderr %q", earlyCode, earlyErr)
	}
	if lateErr != "" {
		t.Fatalf("wf mcp --file wrote to stderr: %q", lateErr)
	}

	// 两次都要有 summary 结果（说明真的打开了那个文件）。
	for _, out := range []string{early, late} {
		if !strings.Contains(out, `page_count\":2`) {
			t.Fatalf("summary did not come from the fixture file: %q", out)
		}
	}
}

// TestPatchRejectsUnknownFields 事务 JSON 里的未知字段必须报错（B-01），
// 而不是被静默丢弃后让调用方以为改成功了。
func TestPatchRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	cases := []struct{ name, ops, want string }{
		{"op 上的未知键", `[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"x","colour":"red"}]`, "colour"},
		{"node 上的未知键", `[{"type":"add_node","page_id":"p_main","node":{"name":"n","kind":"text",
			"rect":{"x":0,"y":0,"w":1,"h":1},"title":"hi"}}]`, "title"},
		{"props 上的未知键", `[{"type":"update_props","page_id":"p_main","node_id":"n_tree",
			"props":{"fontSize":"lg"}}]`, "fontSize"},
		{"包装对象上的未知键", `{"ops":[],"revision":3}`, "revision"},
	}
	for _, tc := range cases {
		code, out, errOut := run(t, tc.ops, "--file", path, "--headless",
			"patch", "--summary", "x")
		if code != ExitError {
			t.Fatalf("%s: code = %d (stdout %q, stderr %q)", tc.name, code, out, errOut)
		}
		if !strings.Contains(errOut, tc.want) {
			t.Fatalf("%s: stderr = %q, want it to name %q", tc.name, errOut, tc.want)
		}
	}
	// 合法事务照常。
	ok := `[{"type":"rename","page_id":"p_main","node_id":"n_tree","name":"sidebar_v2"}]`
	if code, _, errOut := run(t, ok, "--file", path, "--headless",
		"patch", "--summary", "rename"); code != ExitOK {
		t.Fatalf("a valid patch failed: %d %q", code, errOut)
	}
}

// TestSearchUndoRedoCLI wf search / undo / redo 三个新子命令（M-02）。
func TestSearchUndoRedoCLI(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir)

	// search：跨页搜 sidebar（夹具里 n_tree 叫 sidebar_tree）。
	code, out, errOut := run(t, "", "--file", path, "--headless", "search", "sidebar")
	if code != ExitOK {
		t.Fatalf("search: %d %q", code, errOut)
	}
	var res bridge.SearchResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Count == 0 || res.Hits[0].NodeID != "n_tree" {
		t.Fatalf("hits = %+v", res.Hits)
	}

	// search --page：限定单页。
	code, out, _ = run(t, "", "--file", path, "--headless", "search", "sidebar", "--page", "settings_dialog")
	if code != ExitOK {
		t.Fatalf("search --page: %d", code)
	}
	res = bridge.SearchResult{}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Count != 0 {
		t.Fatalf("a page-scoped search leaked hits: %+v", res.Hits)
	}

	// 缺查询词是用法错误。
	if code, _, _ := run(t, "", "--file", path, "--headless", "search"); code != ExitUsage {
		t.Fatalf("search without a query: code = %d, want usage", code)
	}

	// undo / redo：无头模式没有历史，给明确错误而不是崩。
	code, out, errOut = run(t, "", "--file", path, "--headless", "undo")
	if code != ExitError {
		t.Fatalf("undo: code = %d, stdout %q", code, out)
	}
	if !strings.Contains(errOut, "undo stack is empty") || !strings.Contains(errOut, "GUI") {
		t.Fatalf("undo stderr = %q", errOut)
	}
	if code, _, _ := run(t, "", "--file", path, "--headless", "redo"); code != ExitError {
		t.Fatalf("redo: code = %d", code)
	}

	// 三个命令都出现在未知子命令提示里。
	for _, name := range []string{"search", "undo", "redo"} {
		code, _, errOut := run(t, "", name+"x")
		if code != ExitUsage {
			t.Fatalf("%s: code = %d", name, code)
		}
		if !strings.Contains(errOut, name) {
			t.Fatalf("the hint does not list %q: %q", name, errOut)
		}
	}
	// 也都能打印自己的 --help。
	for _, name := range []string{"search", "undo", "redo"} {
		if code, out, _ := run(t, "", name, "--help"); code != ExitOK || !strings.Contains(out, "wf "+name) {
			t.Fatalf("%s --help: code = %d out = %q", name, code, out)
		}
	}
}
