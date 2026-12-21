package main

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func itoa64(x int64) string { return strconv.FormatInt(x, 10) }

func ftoa(x float64) string {
	if x == float64(int64(x)) {
		return strconv.FormatInt(int64(x), 10) + ".0"
	}
	return strconv.FormatFloat(x, 'g', -1, 64)
}

func orStr(vals ...any) any {
	for _, v := range vals {
		if truthy(v) {
			return v
		}
	}
	if len(vals) > 0 {
		return vals[len(vals)-1]
	}
	return nil
}

func readJSONL(path string, fn func(line string)) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			fn(strings.TrimRight(line, "\r\n"))
		}
		if err != nil {
			return
		}
	}
}

func parseObj(line string) map[string]any {
	return obj(jloads(line))
}

// ---------------------------------------------------------------- Claude
func scanClaude(res *toolResult) {
	base := filepath.Join(HOME, ".claude")
	projDir := filepath.Join(base, "projects")
	statsFile := filepath.Join(base, "stats-cache.json")
	if exists(base) || which("claude") {
		res.installed = true
	}
	seenIDs := map[string]bool{}
	sessions := map[string]bool{}
	var jsonlTokens int64
	var files []string
	if exists(projDir) {
		files = walkFiles(projDir, ".jsonl")
	}
	for _, f := range files {
		rel, err := filepath.Rel(projDir, f)
		projFolder := ""
		if err == nil {
			projFolder = strings.Split(rel, string(filepath.Separator))[0]
		}
		readJSONL(f, func(line string) {
			line = strings.TrimSpace(line)
			if line == "" {
				return
			}
			d := parseObj(line)
			if d == nil {
				return
			}
			t := str(d["type"])
			dt := toLocal(d["timestamp"])
			sidV := orStr(d["sessionId"], strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)))
			sid := toStringAny(sidV)
			if t == "user" || t == "assistant" {
				proj := projectName(str(d["cwd"]))
				if proj == "" {
					proj = decodeClaudeFolder(projFolder)
				}
				if !sessions[sid] {
					sessions[sid] = true
					res.addEvent(dt, "session", sp(sid), "")
					if proj != "" && dt != nil && dt.Year() == YEAR {
						res.projects.add(proj, 1)
					}
				}
				res.addEvent(dt, "msg", sp(sid), "")
			}
			if t == "assistant" {
				mv, ok := d["message"]
				if !ok || mv == nil {
					mv = map[string]any{}
				}
				m := obj(mv)
				if m == nil {
					return
				}
				midV := orStr(m["id"], d["uuid"])
				midKey := toStringAny(midV)
				if midV == nil {
					midKey = "\x00nil"
				}
				if seenIDs[midKey] {
					return
				}
				seenIDs[midKey] = true
				uv, ok := m["usage"]
				if !ok || uv == nil {
					uv = map[string]any{}
				}
				u := obj(uv)
				if u == nil {
					return
				}
				i := toInt(u["input_tokens"])
				o := toInt(u["output_tokens"])
				cr := toInt(u["cache_read_input_tokens"])
				cw := toInt(u["cache_creation_input_tokens"])
				tot := i + o + cr + cw
				model := "unknown"
				if truthy(m["model"]) {
					model = toStringAny(m["model"])
				}
				if dt != nil && dt.Year() == YEAR {
					res.tokens.add("input", i)
					res.tokens.add("output", o)
					res.tokens.add("cache_read", cr)
					res.tokens.add("cache_write", cw)
					res.tokens.add("total", tot)
					jsonlTokens += tot
					res.dayTokens[dayOf(*dt)] += tot
					if model != "<synthetic>" {
						res.modelsTokens.add(model, tot)
						res.modelsCalls.add(model, 1)
					}
				}
			}
		})
	}
	res.extra["jsonl_sessions"] = len(sessions)
	res.extra["jsonl_messages"] = res.messages

	if exists(statsFile) {
		var sc map[string]any
		if b, err := os.ReadFile(statsFile); err == nil {
			sc = obj(jloads(string(b)))
		}
		if sc != nil {
			cacheSessions := toInt(sc["totalSessions"])
			cacheMsgs := toInt(sc["totalMessages"])
			type cd struct {
				day      string
				mc, scnt int64
			}
			var cacheDays []cd
			daily, _ := sc["dailyActivity"].([]any)
			for _, it := range daily {
				m := obj(it)
				if m == nil {
					continue
				}
				dd, ok := parseDate(m["date"])
				if !ok {
					continue
				}
				cacheDays = append(cacheDays, cd{dd, toInt(m["messageCount"]), toInt(m["sessionCount"])})
				t := dayTime(dd, 0, 0)
				if res.allTimeEarliest == nil || t.Before(*res.allTimeEarliest) {
					tt := t
					res.allTimeEarliest = &tt
				}
			}
			var cacheTokens int64
			modelTot := newCounter()
			mu := obj(sc["modelUsage"])
			for mo, uv := range mu {
				if u := obj(uv); u != nil {
					tt := toInt(u["inputTokens"]) + toInt(u["outputTokens"]) + toInt(u["cacheReadInputTokens"]) + toInt(u["cacheCreationInputTokens"])
					cacheTokens += tt
					modelTot.add(mo, tt)
				}
			}
			if cacheMsgs > res.messages || cacheTokens > jsonlTokens {
				res.extra["used_stats_cache"] = true
				known := map[string]bool{}
				for _, e := range res.events {
					known[dayOf(e.dt)] = true
				}
				for _, c := range cacheDays {
					if yearOfDay(c.day) != YEAR {
						continue
					}
					if !known[c.day] {
						res.events = append(res.events, event{dayTime(c.day, 12, 0), "daymark"})
						res.dayMsgs[c.day] += c.mc
						for k := int64(0); k < c.scnt; k++ {
							res.addDaySession(c.day, "cache-"+c.day+"-"+itoa64(k))
						}
					}
				}
				if cacheMsgs > res.messages {
					res.messages = cacheMsgs
				}
				missing := cacheSessions - int64(len(res.sessions))
				if missing > 0 {
					for k := int64(0); k < missing; k++ {
						res.sessions["cache-session-"+itoa64(k)] = true
					}
				}
				if cacheTokens > jsonlTokens {
					res.tokens = newCounter()
					for _, uv := range mu {
						if u := obj(uv); u != nil {
							res.tokens.add("input", toInt(u["inputTokens"]))
							res.tokens.add("output", toInt(u["outputTokens"]))
							res.tokens.add("cache_read", toInt(u["cacheReadInputTokens"]))
							res.tokens.add("cache_write", toInt(u["cacheCreationInputTokens"]))
						}
					}
					res.tokens.set("total", res.tokens.get("input")+res.tokens.get("output")+res.tokens.get("cache_read")+res.tokens.get("cache_write"))
					for _, kv := range modelTot.ordered() {
						if kv.k != "<synthetic>" && kv.v > res.modelsTokens.get(kv.k) {
							res.modelsTokens.set(kv.k, kv.v)
						}
					}
					dmt, _ := sc["dailyModelTokens"].([]any)
					for _, it := range dmt {
						m := obj(it)
						if m == nil {
							continue
						}
						dd, ok := parseDate(m["date"])
						tbm, isM := m["tokensByModel"].(map[string]any)
						if !isM && m["tokensByModel"] == nil {
							tbm = map[string]any{}
							isM = true
						}
						if ok && yearOfDay(dd) == YEAR && isM {
							var s int64
							for _, v := range tbm {
								s += toInt(v)
							}
							if s > res.dayTokens[dd] {
								res.dayTokens[dd] = s
							}
						}
					}
				}
			}
		}
	}
	res.hasHistory = len(res.events) > 0 || res.messages > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 ~/.claude/projects 会话日志与 stats-cache.json 统计缓存"
}

func (c *ocounter) ordered() []kv {
	out := make([]kv, 0, len(c.order))
	for _, k := range c.order {
		out = append(out, kv{k, c.m[k]})
	}
	return out
}

func decodeClaudeFolder(name string) string {
	if name == "" {
		return ""
	}
	var parts []string
	for _, p := range strings.Split(name, "-") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return cut(parts[len(parts)-1], 40)
}

// ---------------------------------------------------------------- Codex
var (
	tomlModelRe = regexp.MustCompile(`^\s*model\s*=\s*"([^"]+)"`)
	tomlSecRe   = regexp.MustCompile(`^\s*\[`)
)

func scanCodex(res *toolResult) {
	base := filepath.Join(HOME, ".codex")
	if exists(base) || which("codex") {
		res.installed = true
	}
	db := filepath.Join(base, "state_5.sqlite")
	dbSessions := 0
	if exists(db) {
		conn := openRO(db)
		if conn != nil {
			func() {
				defer conn.Close()
				if tableExists(conn, "threads") {
					cols := columns(conn, "threads")
					var sel []string
					for _, c := range []string{"id", "created_at", "created_at_ms", "updated_at", "cwd", "title", "tokens_used", "model"} {
						if has(cols, c) {
							sel = append(sel, c)
						}
					}
					if len(sel) == 0 {
						return
					}
					for _, r := range queryRows(conn, "select "+strings.Join(sel, ",")+" from threads") {
						dt := toLocal(orStr(r["created_at_ms"], r["created_at"]))
						proj := projectName(str(r["cwd"]))
						title, _ := r["title"].(string)
						added := res.addEvent(dt, "session", sp(toStringAny(r["id"])), title)
						if added {
							dbSessions++
							if proj != "" {
								res.projects.add(proj, 1)
							}
							tk := toInt(r["tokens_used"])
							res.tokens.add("total", tk)
							if dt != nil {
								res.dayTokens[dayOf(*dt)] += tk
							}
							if truthy(r["model"]) {
								mo := toStringAny(r["model"])
								res.modelsTokens.add(mo, tk)
								res.modelsCalls.add(mo, 1)
							}
						}
						dt2 := toLocal(r["updated_at"])
						if dt2 != nil && dt != nil && dayOf(*dt2) != dayOf(*dt) {
							res.addEvent(dt2, "update", nil, "")
						}
					}
				}
			}()
		}
	}
	var files []string
	for _, sub := range []string{"sessions", "archived_sessions"} {
		p := filepath.Join(base, sub)
		if exists(p) {
			files = append(files, walkFiles(p, ".jsonl")...)
		}
	}
	fileSessions := map[string]bool{}
	var durationMS int64
	for _, f := range files {
		sid := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		curModel := ""
		readJSONL(f, func(line string) {
			if !strings.Contains(line, "\"type\"") {
				return
			}
			d := parseObj(line)
			if d == nil {
				return
			}
			t := str(d["type"])
			p := obj(d["payload"])
			if p == nil {
				p = map[string]any{}
			}
			dt := toLocal(d["timestamp"])
			if t == "session_meta" {
				sid = toStringAny(orStr(p["id"], p["session_id"], sid))
				if !fileSessions[sid] {
					fileSessions[sid] = true
					if dbSessions == 0 {
						proj := projectName(str(p["cwd"]))
						added := res.addEvent(dt, "session", sp(sid), "")
						if proj != "" && added {
							res.projects.add(proj, 1)
						}
					}
				}
				return
			}
			if t == "turn_context" {
				if truthy(p["model"]) {
					curModel = toStringAny(p["model"])
				}
				return
			}
			pt := str(p["type"])
			if t == "event_msg" && pt == "user_message" {
				res.addEvent(dt, "msg", nil, "")
			} else if t == "response_item" && pt == "message" && str(p["role"]) == "user" {
				res.addEvent(dt, "usermark", nil, "")
			} else if t == "event_msg" && (pt == "task_complete" || pt == "turn_aborted") {
				if dt != nil && dt.Year() == YEAR {
					durationMS += toInt(p["duration_ms"])
				}
			} else if t == "event_msg" && pt == "token_count" {
				if dbSessions == 0 {
					info := obj(p["info"])
					if info == nil {
						info = map[string]any{}
					}
					last := obj(info["last_token_usage"])
					if last == nil {
						last = map[string]any{}
					}
					if dt != nil && dt.Year() == YEAR && len(last) > 0 {
						tk := toInt(last["total_tokens"])
						res.tokens.add("total", tk)
						res.dayTokens[dayOf(*dt)] += tk
						if curModel != "" {
							res.modelsTokens.add(curModel, tk)
						}
					}
				}
			}
		})
	}
	if res.messages == 0 {
		var um int64
		for _, e := range res.events {
			if e.kind == "usermark" {
				um++
			}
		}
		res.messages = um
	}
	var ev []event
	for _, e := range res.events {
		if e.kind != "usermark" {
			ev = append(ev, e)
		}
	}
	res.events = ev
	if res.messages == 0 {
		var n int64
		for _, e := range res.events {
			if e.kind == "session" {
				n++
			}
		}
		res.messages = n
	}
	if durationMS != 0 {
		res.extra["agent_hours"] = pyRound(float64(durationMS)/3600000.0, 1)
	} else {
		res.extra["agent_hours"] = 0
	}
	cfg := filepath.Join(base, "config.toml")
	if exists(cfg) {
		if b, err := os.ReadFile(cfg); err == nil {
			for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
				if m := tomlModelRe.FindStringSubmatch(line); m != nil {
					res.extra["default_model"] = cut(m[1], 60)
					break
				}
				if tomlSecRe.MatchString(line) {
					break
				}
			}
		}
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 ~/.codex 本地线程库与会话日志"
}

var _ = time.Now
