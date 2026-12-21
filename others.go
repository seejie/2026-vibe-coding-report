package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

func pyRound(x float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.RoundToEven(x*p) / p
}

// ---------------------------------------------------------------- OpenCode
func scanOpenCode(res *toolResult) {
	cands := []string{
		filepath.Join(HOME, ".local", "share", "opencode", "opencode.db"),
		filepath.Join(HOME, "Library", "Application Support", "opencode", "opencode.db"),
	}
	for _, k := range []string{"XDG_DATA_HOME", "LOCALAPPDATA", "APPDATA"} {
		if p := envPath(k); p != "" {
			cands = append(cands, filepath.Join(p, "opencode", "opencode.db"))
		}
	}
	db := firstExisting(cands)
	if db != "" || which("opencode") || exists(filepath.Join(HOME, ".config", "opencode")) {
		res.installed = true
	}
	if db != "" {
		conn := openRO(db)
		if conn != nil {
			func() {
				defer conn.Close()
				tables := tableNames(conn)
				sessTable := ""
				if has(tables, "session_v2") {
					sessTable = "session_v2"
				} else if has(tables, "session") {
					sessTable = "session"
				}
				if sessTable != "" {
					cols := columns(conn, sessTable)
					var sel []string
					for _, c := range []string{"id", "directory", "time_created", "title", "model", "tokens_input", "tokens_output",
						"tokens_reasoning", "tokens_cache_read", "tokens_cache_write"} {
						if has(cols, c) {
							sel = append(sel, c)
						}
					}
					var sessTokensTotal int64
					if len(sel) > 0 {
						for _, r := range queryRows(conn, "select "+strings.Join(sel, ",")+" from "+sessTable) {
							dt := toLocal(r["time_created"])
							proj := projectName(str(r["directory"]))
							title, _ := r["title"].(string)
							added := res.addEvent(dt, "session", sp(toStringAny(r["id"])), title)
							if added {
								if proj != "" {
									res.projects.add(proj, 1)
								}
								mo := r["model"]
								var md any = mo
								if s, ok := mo.(string); ok && strings.HasPrefix(s, "{") {
									md = jloads(s)
								} else if b, ok := mo.([]byte); ok && strings.HasPrefix(string(b), "{") {
									md = jloads(b)
								}
								if m := obj(md); m != nil {
									mo = m["id"]
								}
								var tk int64
								for _, c := range []string{"tokens_input", "tokens_output", "tokens_reasoning", "tokens_cache_read", "tokens_cache_write"} {
									if _, ok := r[c]; ok {
										tk += toInt(r[c])
									}
								}
								if truthy(mo) {
									res.modelsCalls.add(toStringAny(mo), 1)
									res.modelsTokens.add(toStringAny(mo), tk)
								}
								sessTokensTotal += tk
								res.tokens.add("input", toInt(r["tokens_input"]))
								res.tokens.add("output", toInt(r["tokens_output"]))
								res.tokens.add("reasoning", toInt(r["tokens_reasoning"]))
								res.tokens.add("cache_read", toInt(r["tokens_cache_read"]))
								res.tokens.add("cache_write", toInt(r["tokens_cache_write"]))
								if dt != nil {
									res.dayTokens[dayOf(*dt)] += tk
								}
							}
						}
					}
					res.tokens.add("total", sessTokensTotal)
				}
				msgTable := ""
				if has(tables, "session_message") {
					msgTable = "session_message"
				} else if has(tables, "message") {
					msgTable = "message"
				}
				if msgTable != "" {
					cols := columns(conn, msgTable)
					tcol := "null"
					if has(cols, "time_created") {
						tcol = "time_created"
					}
					typecol := "null"
					if has(cols, "type") {
						typecol = "type"
					}
					q := "select " + tcol + " as ts, " + typecol + " as tp from " + msgTable
					if msgTable == "message" && has(cols, "data") {
						q = "select " + tcol + " as ts, data as tp from message"
					}
					for _, row := range queryRows(conn, q) {
						ts, tp := row["ts"], row["tp"]
						if msgTable == "message" {
							dd := obj(jloads(tp))
							if dd != nil {
								tp = dd["role"]
							} else {
								tp = nil
							}
						}
						s, ok := asStr(tp)
						if tp == nil || (ok && (s == "user" || s == "assistant")) {
							res.addEvent(toLocal(ts), "msg", nil, "")
						}
					}
				}
			}()
		}
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 OpenCode 本地数据库"
}

// ---------------------------------------------------------------- Hermes
func scanHermes(res *toolResult) {
	base := filepath.Join(HOME, ".hermes")
	db := filepath.Join(base, "state.db")
	if exists(base) || which("hermes") {
		res.installed = true
	}
	if exists(db) {
		conn := openRO(db)
		if conn != nil {
			func() {
				defer conn.Close()
				if tableExists(conn, "sessions") {
					cols := columns(conn, "sessions")
					var sel []string
					for _, c := range []string{"id", "started_at", "cwd", "git_repo_root", "title", "model"} {
						if has(cols, c) {
							sel = append(sel, c)
						}
					}
					if len(sel) > 0 {
						for _, r := range queryRows(conn, "select "+strings.Join(sel, ",")+" from sessions") {
							dt := toLocal(r["started_at"])
							proj := projectName(str(orStr(r["git_repo_root"], r["cwd"])))
							title, _ := r["title"].(string)
							added := res.addEvent(dt, "session", sp(toStringAny(r["id"])), title)
							if proj != "" && added {
								res.projects.add(proj, 1)
							}
						}
					}
				}
				if tableExists(conn, "messages") {
					cols := columns(conn, "messages")
					if has(cols, "timestamp") {
						rolecol := "null"
						if has(cols, "role") {
							rolecol = "role"
						}
						for _, row := range queryRows(conn, "select timestamp, "+rolecol+" as role from messages") {
							role := row["role"]
							s, _ := asStr(role)
							if role == nil || s == "user" || s == "assistant" {
								res.addEvent(toLocal(row["timestamp"]), "msg", nil, "")
							}
						}
					}
				}
				if tableExists(conn, "session_model_usage") {
					cols := columns(conn, "session_model_usage")
					var sel []string
					for _, c := range []string{"model", "api_call_count", "input_tokens", "output_tokens", "cache_read_tokens",
						"cache_write_tokens", "reasoning_tokens", "first_seen"} {
						if has(cols, c) {
							sel = append(sel, c)
						}
					}
					if len(sel) > 0 {
						for _, r := range queryRows(conn, "select "+strings.Join(sel, ",")+" from session_model_usage") {
							dt := toLocal(r["first_seen"])
							if dt != nil && dt.Year() != YEAR {
								continue
							}
							i := toInt(r["input_tokens"])
							o := toInt(r["output_tokens"])
							cr := toInt(r["cache_read_tokens"])
							cw := toInt(r["cache_write_tokens"])
							rs := toInt(r["reasoning_tokens"])
							tot := i + o + cr + cw + rs
							res.tokens.add("input", i)
							res.tokens.add("output", o)
							res.tokens.add("cache_read", cr)
							res.tokens.add("cache_write", cw)
							res.tokens.add("reasoning", rs)
							res.tokens.add("total", tot)
							if dt != nil {
								res.dayTokens[dayOf(*dt)] += tot
							}
							if truthy(r["model"]) {
								mo := toStringAny(r["model"])
								res.modelsTokens.add(mo, tot)
								res.modelsCalls.add(mo, toInt(r["api_call_count"]))
							}
						}
					}
				}
			}()
		}
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 ~/.hermes/state.db"
}

// ---------------------------------------------------------------- Ollama
type ollamaModel struct {
	Name  string`json:"name"`
	Bytes int64 `json:"bytes"`
}

type ollamaResult struct {
	Installed  bool         `json:"installed"`
	Models     []ollamaModel`json:"models"`
	TotalBytes int64        `json:"total_bytes"`
}

func scanOllama() ollamaResult {
	roots := []string{filepath.Join(HOME, ".ollama", "models")}
	if runtime.GOOS == "windows" {
		if la := envPath("LOCALAPPDATA"); la != "" {
			roots = append(roots, filepath.Join(la, "Ollama", "models"))
		}
	}
	if em := envPath("OLLAMA_MODELS"); em != "" {
		roots = append([]string{em}, roots...)
	}
	res := ollamaResult{Installed: which("ollama"), Models: []ollamaModel{}}
	seenBlobs := map[string]bool{}
	for _, root := range roots {
		man := filepath.Join(root, "manifests")
		if !exists(man) {
			continue
		}
		res.Installed = true
		filepath.WalkDir(man, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(man, p)
			if err != nil {
				return nil
			}
			parts := strings.Split(rel, string(filepath.Separator))
			if len(parts) < 2 {
				return nil
			}
			name, tag := parts[len(parts)-2], parts[len(parts)-1]
			ns := "library"
			if len(parts) >= 3 {
				ns = parts[len(parts)-3]
			}
			label := name + ":" + tag
			if ns != "library" {
				label = ns + "/" + name + ":" + tag
			}
			var size int64
			if b, err := os.ReadFile(p); err == nil {
				if mj := obj(jloads(string(b))); mj != nil {
					layers := []any{mj["config"]}
					if ls, ok := mj["layers"].([]any); ok {
						layers = append(layers, ls...)
					}
					for _, l := range layers {
						lm := obj(l)
						if lm == nil {
							continue
						}
						dg := str(lm["digest"])
						if dg == "" {
							continue
						}
						if !seenBlobs[dg] {
							seenBlobs[dg] = true
							blob := filepath.Join(root, "blobs", strings.ReplaceAll(dg, ":", "-"))
							if st, err := os.Stat(blob); err == nil {
								size += st.Size()
							} else {
								size += toInt(lm["size"])
							}
						}
					}
				}
			}
			res.Models = append(res.Models, ollamaModel{label, size})
			res.TotalBytes += size
			return nil
		})
	}
	sort.SliceStable(res.Models, func(i, j int) bool { return res.Models[i].Bytes > res.Models[j].Bytes })
	return res
}

// ---------------------------------------------------------------- other tools
type otherDef struct {
	name, cat         string
	appKeys, clis, cfgs []string
}

var otherTools = []otherDef{
	{"Windsurf", "AI 编程 IDE", []string{"windsurf"}, []string{"windsurf"}, []string{".windsurf", ".codeium"}},
	{"Trae", "AI 编程 IDE", []string{"trae"}, []string{"trae"}, []string{".trae"}},
	{"Trae CN", "AI 编程 IDE", []string{"trae cn"}, nil, []string{".trae-cn"}},
	{"Qoder", "AI 编程 IDE", []string{"qoder"}, []string{"qoder"}, []string{".qoder"}},
	{"Antigravity", "AI 编程 IDE", []string{"antigravity"}, nil, []string{".antigravity", ".gemini/antigravity"}},
	{"ChatGPT", "桌面 AI 助手", []string{"chatgpt"}, nil, []string{".chatgpt"}},
	{"Claude Desktop", "桌面 AI 助手", []string{"claude"}, nil, nil},
	{"Grok Bot", "AI 个人助理", []string{"grok bot"}, nil, nil},
	{"Grok Build", "AI 编程工具", []string{"grok build"}, nil, nil},
	{"通义千问 Qianwen", "桌面 AI 助手", []string{"qianwen", "tongyi"}, nil, nil},
	{"CC Switch", "模型切换器", []string{"cc switch", "ccswitch"}, nil, []string{".cc-switch"}},
	{"Muse", "AI 创作工具", []string{"muse"}, nil, nil},
	{"OpenClaw", "开源 AI Agent", []string{"openclaw"}, []string{"openclaw"}, []string{".openclaw", ".clawdbot", ".moltbot"}},
	{"OpenCode 桌面版", "开源 AI 编程终端", []string{"opencode"}, nil, nil},
	{"Hermes 桌面版", "本地 AI Agent", []string{"hermes"}, nil, nil},
	{"Ollama 桌面版", "本地大模型运行时", []string{"ollama"}, nil, nil},
	{"Aider", "AI 结对编程 CLI", nil, []string{"aider"}, []string{".aider.conf.yml"}},
	{"Gemini CLI", "AI 终端 Agent", nil, []string{"gemini"}, []string{".gemini"}},
	{"LM Studio", "本地大模型运行时", []string{"lm studio", "lmstudio"}, []string{"lms"}, []string{".lmstudio", ".cache/lm-studio"}},
	{"ZCode", "AI 编程工具", []string{"zcode"}, nil, []string{".zcode"}},
	{"CodeBuddy", "AI 编程插件", []string{"codebuddy"}, []string{"codebuddy"}, []string{".codebuddy"}},
	{"Goose", "开源 AI Agent", []string{"goose"}, []string{"goose"}, []string{".config/goose"}},
	{"Cline CLI", "AI 编程 Agent", nil, []string{"cline"}, []string{".cline"}},
	{"Qwen Code", "AI 终端 Agent", nil, []string{"qwen"}, []string{".qwen"}},
	{"Marvis", "桌面 AI 助手", []string{"marvis"}, nil, []string{".marvis"}},
	{"千问", "AI 工作台", []string{"qwenwork", "qwenworkcn"}, nil, []string{".qwenworkcn"}},
	{"T3", "AI 编程 / 聊天工具", []string{"t3", "t3 chat", "t3 code", "t3code"}, []string{"t3"}, []string{".t3"}},
	{"Orca", "AI Agent 编排工具", []string{"orca"}, nil, []string{".orca"}},
	{"豆包", "桌面 AI 助手", []string{"doubao", "豆包"}, nil, []string{"Doubao", ".doubao"}},
}

type extDef struct {
	label string
	pats  []string
}

var extPatterns = []extDef{
	{"GitHub Copilot", []string{"github.copilot"}},
	{"Cline", []string{"saoudrizwan.claude-dev", "cline.cline"}},
	{"Roo Code", []string{"rooveterinaryinc.roo-cline", "roo-code"}},
	{"Continue", []string{"continue.continue"}},
	{"Kilo Code", []string{"kilocode.kilo-code"}},
	{"Claude Code 插件", []string{"anthropic.claude-code"}},
	{"通义灵码", []string{"alibaba-cloud.tongyi-lingma"}},
	{"MarsCode / TRAE 插件", []string{"marscode.marscode"}},
	{"CodeGeeX", []string{"aminer.codegeex"}},
	{"Codeium", []string{"codeium.codeium"}},
	{"Gemini Code Assist", []string{"google.geminicodeassist"}},
	{"Tabnine", []string{"tabnine.tabnine-vscode"}},
}

var extDirs = []string{".vscode/extensions", ".vscode-insiders/extensions", ".cursor/extensions", ".windsurf/extensions",
	".trae/extensions", ".qoder/extensions", ".antigravity/extensions", ".vscode-oss/extensions"}

func listApps() []string {
	var names []string
	var dirs []string
	switch runtime.GOOS {
	case "darwin":
		dirs = []string{"/Applications", filepath.Join(HOME, "Applications"), "/Applications/Utilities"}
	case "windows":
		for _, k := range []string{"LOCALAPPDATA", "PROGRAMFILES", "PROGRAMFILES(X86)"} {
			if p := envPath(k); p != "" {
				dirs = append(dirs, filepath.Join(p, "Programs"), p)
			}
		}
		if ad := envPath("APPDATA"); ad != "" {
			dirs = append(dirs, filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs"))
		}
		if pd := envPath("PROGRAMDATA"); pd != "" {
			dirs = append(dirs, filepath.Join(pd, "Microsoft", "Windows", "Start Menu", "Programs"))
		}
	default:
		dirs = []string{"/usr/share/applications", filepath.Join(HOME, ".local", "share", "applications"),
			"/var/lib/flatpak/exports/share/applications", "/usr/share/applications", "/opt"}
	}
	for _, d := range dirs {
		if !exists(d) {
			continue
		}
		for _, it := range listDir(d) {
			names = append(names, strings.ToLower(it))
		}
		if runtime.GOOS == "windows" {
			for _, sub := range listDir(d) {
				sp := filepath.Join(d, sub)
				if st, err := os.Stat(sp); err == nil && st.IsDir() {
					for _, it := range listDir(sp) {
						names = append(names, strings.ToLower(it))
					}
				}
			}
		}
	}
	return names
}

type otherTool struct {
	Name     string`json:"name"`
	Category string`json:"category"`
}

func scanOtherTools() []otherTool {
	apps := listApps()
	found := []otherTool{}
	for _, t := range otherTools {
		hit := false
		for _, a := range apps {
			base := a
			base = strings.TrimSuffix(base, ".app")
			base = strings.TrimSuffix(base, ".lnk")
			base = strings.TrimSuffix(base, ".desktop")
			for _, k := range t.appKeys {
				if base == k || strings.HasPrefix(base, k+" ") || strings.HasPrefix(base, k+"-") || (len([]rune(k)) > 5 && strings.Contains(base, k)) {
					hit = true
					break
				}
			}
			if hit {
				break
			}
		}
		if !hit {
			for _, c := range t.clis {
				if which(c) {
					hit = true
					break
				}
			}
		}
		if !hit {
			for _, c := range t.cfgs {
				if exists(filepath.Join(HOME, filepath.FromSlash(c))) {
					hit = true
					break
				}
			}
		}
		if hit {
			found = append(found, otherTool{t.name, t.cat})
		}
	}
	supportNames := map[string]bool{}
	for _, d := range appSupportDirs() {
		for _, it := range listDir(d) {
			supportNames[strings.ToLower(it)] = true
		}
	}
	extraSupport := [][2]string{
		{"claude", "Claude Desktop"},
		{"com.ccswitch.desktop", "CC Switch"},
		{"trae cn", "Trae CN"},
		{"trae", "Trae"},
		{"qoder", "Qoder"},
		{"antigravity", "Antigravity"},
		{"windsurf", "Windsurf"},
	}
	coreInstalled := map[string]bool{}
	for _, nm := range [][2]string{{"Claude Code", ".claude"}, {"Codex", ".codex"}, {"Cursor", ".cursor"}} {
		if exists(filepath.Join(HOME, nm[1])) {
			coreInstalled[nm[0]] = true
		}
	}
	have := map[string]bool{}
	for _, f := range found {
		have[f.Name] = true
	}
	for k := range coreInstalled {
		have[k] = true
	}
	for _, kv := range extraSupport {
		if supportNames[kv[0]] && !have[kv[1]] {
			found = append(found, otherTool{kv[1], "桌面 AI 应用"})
			have[kv[1]] = true
		}
	}
	exts := map[string]bool{}
	for _, ed := range extDirs {
		for _, it := range listDir(filepath.Join(HOME, filepath.FromSlash(ed))) {
			exts[strings.ToLower(it)] = true
		}
	}
	for _, ep := range extPatterns {
		hit := false
		for e := range exts {
			for _, pt := range ep.pats {
				if strings.HasPrefix(e, pt) || strings.Contains(e, pt) {
					hit = true
				}
			}
		}
		if hit && !have[ep.label] {
			found = append(found, otherTool{ep.label, "编辑器 AI 插件"})
			have[ep.label] = true
		}
	}
	return found
}

var _ = json.Marshal
var _ = regexp.MustCompile
