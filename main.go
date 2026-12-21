package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed web/index.html
var htmlPage []byte

func runtimeGOOSName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	}
	return "Linux"
}

// orderedMap keeps JSON key order
type kvAny struct {
	k string
	v any
}
type orderedMap []kvAny

func (o orderedMap) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(kv.k)
		b.Write(k)
		b.WriteByte(':')
		v, err := marshalJSON(kv.v)
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func marshalJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

func marshalIndent(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(v)
	return strings.TrimRight(b.String(), "\n")
}

// ---------------------------------------------------------------- scan state
type scanState struct {
	mu      sync.Mutex
	percent int
	stage   string
	logs    []string
	done    bool
	data    any
	err     any
}

var STATE = &scanState{stage: "准备开始…", logs: []string{}}

func (s *scanState) update(percent int, stage string, log string, hasLog bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if percent >= 0 && percent > s.percent {
		s.percent = percent
	}
	if stage != "" {
		s.stage = stage
	}
	if hasLog {
		s.logs = append(s.logs, log)
	}
}

func (s *scanState) snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	logs := append([]string{}, s.logs...)
	return map[string]any{"percent": s.percent, "stage": s.stage, "logs": logs, "done": s.done, "data": s.data, "error": s.err}
}

func step(state *scanState, pct int, stage, log string, pause time.Duration) {
	if state != nil {
		state.update(pct, stage, log, log != "")
	}
	if pause > 0 {
		time.Sleep(pause)
	}
}

func safeScan(fn func(*toolResult), r *toolResult) {
	defer func() {
		if e := recover(); e != nil {
			r.note = fmt.Sprintf("扫描时跳过：%v", e)
		}
	}()
	fn(r)
}

func runScan(state *scanState, pause time.Duration) map[string]any {
	t0 := time.Now()
	step(state, 4, "正在检测本机已安装 AI 工具…", "", pause)
	others := []otherTool{}
	func() {
		defer func() { recover() }()
		others = scanOtherTools()
	}()
	ollama := ollamaResult{Models: []ollamaModel{}}
	func() {
		defer func() { recover() }()
		ollama = scanOllama()
	}()
	type planItem struct {
		name, cat, label string
		fn               func(*toolResult)
	}
	plan := []planItem{
		{"Cursor", "AI 编程 IDE", "✓ 扫描 Cursor 历史与代码追踪", scanCursor},
		{"Claude Code", "AI 终端编程 Agent", "✓ 扫描 Claude Code 会话与统计缓存", scanClaude},
		{"Codex", "AI 编程 Agent", "✓ 扫描 Codex 线程与会话日志", scanCodex},
		{"OpenCode", "开源 AI 编程终端", "✓ 扫描 OpenCode 本地数据库", scanOpenCode},
		{"Hermes", "本地 AI Agent 平台", "✓ 扫描 Hermes 会话与模型用量", scanHermes},
		{"Antigravity", "AI 编程 IDE", "✓ 扫描 Antigravity 会话与 transcript", scanAntigravity},
		{"Grok Build", "AI 编程工具", "✓ 扫描 Grok Build 本地会话", scanGrokBuild},
		{"Orca", "AI Agent 编排工具", "✓ 扫描 Orca 本地会话库", scanOrca},
		{"Marvis", "桌面 AI 助手", "✓ 扫描 Marvis 本地会话与用量", scanMarvis},
		{"千问", "AI 工作台", "✓ 扫描千问工作台本地会话", scanQwen},
	}
	var results []*toolResult
	pct := 12.0
	for _, p := range plan {
		r := newTool(p.name, p.cat)
		step(state, int(pct), "正在扫描 "+p.name+"…", "", pause)
		safeScan(p.fn, r)
		results = append(results, r)
		var detail string
		if r.hasHistory {
			detail = fmt.Sprintf("扫描 %s：%d 场会话 · %s 条交互", p.name, len(r.sessions), comma(r.messages))
		} else if r.installed {
			detail = fmt.Sprintf("扫描 %s：已安装，暂无 2026 本地会话记录", p.name)
		} else {
			detail = fmt.Sprintf("扫描 %s：未检测到", p.name)
		}
		pct += 64.0 / float64(len(plan))
		step(state, int(pct), p.label, "✓ "+detail, pause)
	}
	nInst := 0
	for _, r := range results {
		if r.installed {
			nInst++
		}
	}
	step(state, 80, "已完成已安装 AI 工具检测", fmt.Sprintf("✓ 检测已安装 AI 工具：共发现 %d 款候选", len(others)+nInst), pause)
	if ollama.Installed {
		step(state, 84, "已完成 Ollama 本地模型扫描", fmt.Sprintf("✓ 扫描 Ollama 本地模型：%d 个", len(ollama.Models)), pause)
	} else {
		step(state, 84, "已完成 Ollama 本地模型扫描", "✓ Ollama：未检测到本地模型", pause)
	}
	step(state, 90, "正在聚合年度 Token 与深夜记录…", "", pause)
	data := aggregate(results, others, ollama)
	data["scan_seconds"] = pyRound(time.Since(t0).Seconds(), 2)
	step(state, 100, "准备就绪 ✨", "✓ 聚合年度 Token 与深夜记录：完成", pause)
	cleanupTemp()
	return data
}

func scanWorker() {
	defer cleanupTemp()
	defer func() {
		if e := recover(); e != nil {
			var data any
			func() {
				defer func() { recover() }()
				data = aggregate(nil, []otherTool{}, ollamaResult{Models: []ollamaModel{}})
			}()
			STATE.mu.Lock()
			STATE.err = fmt.Sprintf("%v", e)
			STATE.data = data
			STATE.done = true
			STATE.percent = 100
			STATE.logs = append(STATE.logs, "扫描过程中遇到问题，已使用可用数据继续")
			STATE.mu.Unlock()
		}
	}()
	data := runScan(STATE, 250*time.Millisecond)
	STATE.mu.Lock()
	STATE.data = data
	STATE.done = true
	STATE.percent = 100
	STATE.mu.Unlock()
}

// ---------------------------------------------------------------- http
func send(w http.ResponseWriter, code int, body []byte, ctype string) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(body)
}

func handler(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch path {
	case "/", "/index.html":
		send(w, 200, htmlPage, "text/html; charset=utf-8")
	case "/api/status":
		b, _ := marshalJSON(STATE.snapshot())
		send(w, 200, b, "application/json; charset=utf-8")
	case "/favicon.ico":
		send(w, 204, nil, "image/x-icon")
	default:
		send(w, 404, []byte("Not Found"), "text/plain; charset=utf-8")
	}
}

func openBrowser(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	cmd.Start()
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func main() {
	setupConsole()
	jsonOnly := flag.Bool("json-only", false, "只打印扫描结果 JSON 并退出，不启动浏览器")
	noBrowser := flag.Bool("no-browser", false, "启动服务但不自动打开浏览器")
	port := flag.Int("port", 0, "监听端口（默认 0 = 随机空闲端口）")
	home := flag.String("home", "", "")
	personaJSON := flag.String("persona-json", "", "")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "2026 Vibe Coding 年终总结 · 离线本机扫描程序")
		fmt.Fprintln(os.Stderr, "  --json-only    只打印扫描结果 JSON 并退出")
		fmt.Fprintln(os.Stderr, "  --no-browser   启动服务但不自动打开浏览器")
		fmt.Fprintln(os.Stderr, "  --port <n>     监听端口（默认随机空闲端口）")
	}
	flag.Parse()
	if *personaJSON != "" {
		refreshPersonaFile(*personaJSON)
		return
	}
	if *home != "" {
		HOME = expandHome(*home)
	}

	if *jsonOnly {
		data := runScan(nil, 0)
		fmt.Println(marshalIndent(data))
		return
	}

	go scanWorker()

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Println("无法启动本地服务：", err)
			return
		}
	}
	p := ln.Addr().(*net.TCPAddr).Port
	u := fmt.Sprintf("http://127.0.0.1:%d/", p)
	fmt.Println(strings.Repeat("=", 56))
	fmt.Println("  2026 Vibe Coding 年终总结 · 精彩即将开启")
	fmt.Println("  本地地址：" + u)
	fmt.Println("  全程仅在本机离线运行，只读扫描，不上传任何数据。")
	fmt.Println("  浏览完毕后，回到此窗口按 Ctrl+C 或直接关闭窗口即可退出。")
	fmt.Println(strings.Repeat("=", 56))
	if !*noBrowser {
		time.AfterFunc(400*time.Millisecond, func() { openBrowser(u) })
	}
	srv := &http.Server{Handler: http.HandlerFunc(handler)}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	go func() {
		<-ch
		fmt.Println("\n已退出，感谢使用！")
		cleanupTemp()
		os.Exit(0)
	}()
	srv.Serve(ln)
}

var _ = url.Parse

// refreshPersonaFile 读取已有扫描结果 JSON，仅用新的称号逻辑重算 persona 字段后写回。
func refreshPersonaFile(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var S map[string]any
	if err := json.Unmarshal(b, &S); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	S["persona"] = buildPersona(S)
	out, err := json.MarshalIndent(S, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(path, append(out, '\n'), 0644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
