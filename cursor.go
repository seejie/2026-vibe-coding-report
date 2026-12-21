package main

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type event struct {
	dt   time.Time
	kind string
}

type toolResult struct {
	name, category   string
	installed        bool
	hasHistory       bool
	sessions         map[string]bool
	messages         int64
	tokens           *ocounter
	events           []event
	allTimeEarliest  *time.Time
	projects         *ocounter
	modelsTokens     *ocounter
	modelsCalls      *ocounter
	titles           []string
	extra            map[string]any
	note             string
	dayTokens        map[string]int64
	dayMsgs          map[string]int64
	daySessions      map[string]map[string]bool
	daySessionsOrder []string
	touch       []touchRec
}

func newTool(name, cat string) *toolResult {
	return &toolResult{
		name: name, category: cat,
		sessions: map[string]bool{}, tokens: newCounter(), projects: newCounter(),
		modelsTokens: newCounter(), modelsCalls: newCounter(), extra: map[string]any{},
		dayTokens: map[string]int64{}, dayMsgs: map[string]int64{}, daySessions: map[string]map[string]bool{},
	}
}

type touchRec struct {
	dt  time.Time
	sid string
}

// addTouch records that a session was active at dt (used only for the recent-30-day stats)
func (r *toolResult) addTouch(dt *time.Time, sid string) {
	if dt == nil {
		return
	}
	r.touch = append(r.touch, touchRec{*dt, sid})
}

func (r *toolResult) addDaySession(day, sid string) {
	if _, ok := r.daySessions[day]; !ok {
		r.daySessions[day] = map[string]bool{}
	}
	r.daySessions[day][sid] = true
}

// addEvent: sessionID nil means no session; hasSID flag
func (r *toolResult) addEvent(dt *time.Time, kind string, sid *string, title string) bool {
	if dt == nil {
		return false
	}
	if r.allTimeEarliest == nil || dt.Before(*r.allTimeEarliest) {
		t := *dt
		r.allTimeEarliest = &t
	}
	if dt.Year() != YEAR {
		return false
	}
	before := len(r.sessions)
	r.events = append(r.events, event{*dt, kind})
	d := dayOf(*dt)
	if kind == "msg" {
		r.messages++
		r.dayMsgs[d]++
	}
	if sid != nil {
		r.sessions[*sid] = true
		r.addDaySession(d, *sid)
		r.touch = append(r.touch, touchRec{*dt, *sid})
	}
	if title != "" && kind == "session" {
		r.titles = append(r.titles, title)
	}
	_ = before
	return sid != nil && len(r.sessions) > before
}

func sp(s string) *string { return &s }

var splitPath = regexp.MustCompile(`[\\/]`)

func projectName(path string) string {
	if path == "" {
		return ""
	}
	p := strings.TrimRight(path, "/\\")
	parts := splitPath.Split(p, -1)
	base := parts[len(parts)-1]
	if base == "" {
		return ""
	}
	if base == filepath.Base(HOME) || p == HOME || p == "/" || p == "" {
		return ""
	}
	switch strings.ToLower(base) {
	case "tmp", "temp", "desktop", "documents", "downloads":
		return ""
	}
	r := []rune(base)
	if len(r) > 40 {
		return string(r[:40])
	}
	return base
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// uriPath from workspaceIdentifier.uri
func uriPath(wi any) (string, bool) {
	m := obj(wi)
	if m == nil {
		return "", false
	}
	u := obj(m["uri"])
	if u == nil {
		return "", false
	}
	if v, ok := u["fsPath"]; ok && truthy(v) {
		return str(v), true
	}
	if v, ok := u["path"]; ok && truthy(v) {
		return str(v), true
	}
	// python: uri.get("fsPath") or uri.get("path") -> falsy gives None -> project None
	return "", false
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case json_num:
		return toInt(x) != 0
	case float64:
		return x != 0
	case int64:
		return x != 0
	}
	return true
}

type json_num = interface{ String() string }

// ---------------------------------------------------------------- Cursor
func scanCursor(res *toolResult) {
	var cands []string
	for _, d := range appSupportDirs() {
		cands = append(cands, filepath.Join(d, "Cursor", "User", "globalStorage", "state.vscdb"))
	}
	db := firstExisting(cands)
	track := filepath.Join(HOME, ".cursor", "ai-tracking", "ai-code-tracking.db")
	if db != "" || exists(filepath.Join(HOME, ".cursor")) || exists(track) {
		res.installed = true
	}
	compWS := map[string]string{}
	if db != "" {
		conn := openRO(db)
		if conn != nil {
			func() {
				defer conn.Close()
				defer func() {
					if e := recover(); e != nil {
						res.note = "Cursor 数据库部分读取失败"
					}
				}()
				if tableExists(conn, "composerHeaders") {
					for _, row := range queryRows(conn, "select composerId, workspaceId, value from composerHeaders") {
						d := obj(jloads(row["value"]))
						var fp string
						if d != nil {
							fp, _ = uriPath(d["workspaceIdentifier"])
						}
						compWS[str(row["composerId"])] = projectName(fp)
					}
				}
				if tableExists(conn, "cursorDiskKV") {
					compCreated := map[string]*time.Time{}
					for _, row := range queryRows(conn, "select key, value from cursorDiskKV where key >= 'composerData:' and key < 'composerData;'") {
						d := obj(jloads(row["value"]))
						if d == nil {
							continue
						}
						key := str(row["key"])
						cid := key
						if i := strings.Index(key, ":"); i >= 0 {
							cid = key[i+1:]
						}
						dt := toLocal(d["createdAt"])
						compCreated[cid] = dt
						proj := compWS[cid]
						if proj == "" {
							fp, _ := uriPath(d["workspaceIdentifier"])
							proj = projectName(fp)
						}
						name, nameOK := d["name"].(string)
						if mc := obj(d["modelConfig"]); mc != nil && truthy(mc["modelName"]) {
							if dt != nil && dt.Year() == YEAR {
								res.modelsCalls.add(toStringAny(mc["modelName"]), 1)
							}
						}
						title := ""
						if nameOK {
							title = name
						}
						added := res.addEvent(dt, "session", sp(cid), title)
						if proj != "" && added {
							res.projects.add(proj, 1)
						}
						if dt == nil {
							dt2 := toLocal(d["lastUpdatedAt"])
							res.addEvent(dt2, "session", sp(cid), "")
						}
					}
					var userMsgs, tokIn, tokOut int64
					for _, row := range queryRows(conn, "select key, value from cursorDiskKV where key >= 'bubbleId:' and key < 'bubbleId;'") {
						d := obj(jloads(row["value"]))
						if d == nil {
							continue
						}
						parts := strings.Split(str(row["key"]), ":")
						cid := ""
						hasCID := false
						if len(parts) >= 3 {
							cid = parts[1]
							hasCID = true
						}
						dt := toLocal(d["createdAt"])
						if dt == nil && hasCID {
							if c, ok := compCreated[cid]; ok {
								dt = c
							}
						}
						if toInt(d["type"]) == 1 && isNumEq(d["type"], 1) {
							res.addEvent(dt, "msg", nil, "")
							if dt != nil && dt.Year() == YEAR {
								userMsgs++
							}
						}
						if tc := obj(d["tokenCount"]); tc != nil && dt != nil && dt.Year() == YEAR {
							i := toInt(tc["inputTokens"])
							o := toInt(tc["outputTokens"])
							tokIn += i
							tokOut += o
							res.dayTokens[dayOf(*dt)] += i + o
						}
						if hasCID && dt != nil {
							res.addTouch(dt, cid)
						}
						if mi := obj(d["modelInfo"]); mi != nil && truthy(mi["modelName"]) && dt != nil && dt.Year() == YEAR {
							res.modelsCalls.add(toStringAny(mi["modelName"]), 0)
						}
					}
					res.tokens.add("input", tokIn)
					res.tokens.add("output", tokOut)
					res.tokens.add("total", tokIn+tokOut)
					res.extra["user_messages"] = userMsgs
				}
			}()
		}
	}
	if exists(track) {
		res.installed = true
		conn := openRO(track)
		if conn != nil {
			func() {
				defer conn.Close()
				if tableExists(conn, "scored_commits") {
					var commits, compLines, tabLines, humanLines int64
					for _, r := range queryRows(conn, "select * from scored_commits") {
						var dt *time.Time
						if v, ok := r["scoredAt"]; ok {
							dt = toLocal(v)
						}
						if dt == nil {
							if v, ok := r["commitDate"]; ok {
								dt = toLocal(v)
							}
						}
						if dt == nil {
							continue
						}
						res.addEvent(dt, "commit", nil, "")
						if dt.Year() != YEAR {
							continue
						}
						commits++
						g := func(c string) int64 {
							if v, ok := r[c]; ok {
								return toInt(v)
							}
							return 0
						}
						compLines += g("composerLinesAdded")
						tabLines += g("tabLinesAdded")
						humanLines += g("humanLinesAdded")
					}
					res.extra["ai_commits"] = commits
					res.extra["ai_lines"] = compLines + tabLines
					res.extra["composer_lines"] = compLines
					res.extra["tab_lines"] = tabLines
					res.extra["human_lines"] = humanLines
				}
				if tableExists(conn, "ai_code_hashes") {
					cols := columns(conn, "ai_code_hashes")
					if has(cols, "timestamp") {
						for _, r := range queryRows(conn, "select timestamp from ai_code_hashes") {
							res.addEvent(toLocal(r["timestamp"]), "code", nil, "")
						}
					}
					if has(cols, "model") {
						for _, r := range queryRows(conn, "select model from ai_code_hashes where model is not null") {
							if truthy(r["model"]) {
								res.modelsCalls.add(toStringAny(r["model"]), 0)
							}
						}
					}
				}
			}()
		}
	}
	res.hasHistory = len(res.events) > 0
	if res.note == "" {
		res.note = "来自 Cursor 本地状态库与 AI 代码追踪库（Cursor 本地不完整记录 Token）"
	}
}

func toStringAny(v any) string {
	if s, ok := asStr(v); ok {
		return s
	}
	switch x := v.(type) {
	case int64:
		return itoa64(x)
	case float64:
		return ftoa(x)
	case bool:
		if x {
			return "True"
		}
		return "False"
	}
	if n, ok := v.(interface{ String() string }); ok {
		return n.String()
	}
	return ""
}

// isNumEq: python d.get("type") == 1 ; strings never equal 1
func isNumEq(v any, n int64) bool {
	switch x := v.(type) {
	case int64:
		return x == n
	case float64:
		return x == float64(n)
	case json.Number:
		return toInt(x) == n
	case bool:
		return (x && n == 1) || (!x && n == 0)
	}
	return false
}
