package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func dirsOf(p string) []string {
	ents, err := os.ReadDir(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func readJSONFile(p string) any {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	return jloads(string(b))
}

// ---------------------------------------------------------------- Antigravity
func antigravityRoots() []string {
	roots := []string{filepath.Join(HOME, ".gemini", "antigravity")}
	for _, d := range appSupportDirs() {
		roots = append(roots, filepath.Join(d, "Antigravity"))
	}
	return roots
}

func scanAntigravity(res *toolResult) {
	roots := antigravityRoots()
	for _, r := range roots {
		if exists(r) {
			res.installed = true
		}
	}
	root := filepath.Join(HOME, ".gemini", "antigravity")
	if !exists(root) {
		return
	}
	ids := map[string]bool{}
	for _, f := range listDir(filepath.Join(root, "conversations")) {
		if strings.HasSuffix(f, ".db") {
			ids[strings.TrimSuffix(f, ".db")] = true
		}
	}
	for _, d := range dirsOf(filepath.Join(root, "brain")) {
		ids[d] = true
	}
	summaries := map[string]map[string]any{}
	sumDB := filepath.Join(root, "conversation_summaries.db")
	if exists(sumDB) {
		if conn := openRO(sumDB); conn != nil {
			func() {
				defer conn.Close()
				if tableExists(conn, "conversation_summaries") {
					for _, row := range queryRows(conn, "select * from conversation_summaries") {
						summaries[str(row["conversation_id"])] = row
						ids[str(row["conversation_id"])] = true
					}
				}
			}()
		}
	}
	for id := range ids {
		if id == "" {
			continue
		}
		tp := filepath.Join(root, "brain", id, ".system_generated", "logs", "transcript.jsonl")
		var first, last *time.Time
		counted := false
		if exists(tp) {
			readJSONL(tp, func(line string) {
				d := parseObj(line)
				if d == nil {
					return
				}
				dt := toLocal(d["created_at"])
				if dt != nil {
					if first == nil || dt.Before(*first) {
						first = dt
					}
					if last == nil || dt.After(*last) {
						last = dt
					}
				}
				typ := str(d["type"])
				if typ == "USER_INPUT" || typ == "PLANNER_RESPONSE" {
					res.addEvent(dt, "msg", nil, "")
					if dt != nil {
						res.addTouch(dt, id)
					}
				}
				if typ == "PLANNER_RESPONSE" && dt != nil && dt.Year() == YEAR {
					i := toInt(d["input_tokens"])
					cr := toInt(d["cache_read_tokens"])
					o := toInt(d["output_tokens"])
					tot := i + cr + o
					if tot > 0 {
						res.tokens.add("input", i)
						res.tokens.add("cache_read", cr)
						res.tokens.add("output", o)
						res.tokens.add("total", tot)
						res.dayTokens[dayOf(*dt)] += tot
					}
					if m := str(d["model"]); m != "" {
						res.modelsTokens.add(m, tot)
						res.modelsCalls.add(m, 1)
					}
				}
				counted = true
			})
		}
		s := summaries[id]
		start := first
		if start == nil && s != nil {
			start = toLocal(s["last_user_input_time"])
			if start == nil {
				start = toLocal(s["last_modified_time"])
			}
		}
		if start == nil {
			if st, err := os.Stat(filepath.Join(root, "conversations", id+".db")); err == nil {
				t := st.ModTime()
				start = &t
			}
		}
		title := ""
		if s != nil {
			title = str(s["title"])
		}
		added := res.addEvent(start, "session", sp(id), title)
		if added && s != nil {
			ws := str(s["workspace_uris"])
			var arr []any
			if json.Unmarshal([]byte(ws), &arr) == nil && len(arr) > 0 {
				if p := projectName(strings.TrimPrefix(str(arr[0]), "file://")); p != "" {
					res.projects.add(p, 1)
				}
			}
		}
		if last != nil {
			res.addTouch(last, id)
		}
		if s != nil {
			if lm := toLocal(s["last_modified_time"]); lm != nil {
				res.addTouch(lm, id)
			}
		}
		_ = counted
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 ~/.gemini/antigravity 本地会话库与 transcript 日志"
}

// ---------------------------------------------------------------- Grok Build
func scanGrokBuild(res *toolResult) {
	base := filepath.Join(HOME, ".grok", "agent-host-daemon")
	if exists(filepath.Join(HOME, ".grok")) || exists(base) {
		res.installed = true
	}
	sessDir := filepath.Join(base, "sessions")
	type meta struct {
		created, updated *time.Time
		title            string
		proj             string
	}
	metas := map[string]*meta{}
	for _, id := range dirsOf(sessDir) {
		m := obj(readJSONFile(filepath.Join(sessDir, id, "meta.json")))
		if m == nil {
			continue
		}
		sid := str(m["sessionId"])
		if sid == "" {
			sid = id
		}
		mm := &meta{created: toLocal(m["createdAtMs"]), updated: toLocal(m["updatedAtMs"]), title: str(m["title"])}
		if ws, ok := m["workspacePaths"].([]any); ok && len(ws) > 0 {
			mm.proj = projectName(str(ws[0]))
		}
		metas[sid] = mm
		metas[id] = mm
	}
	// transcripts: count user/assistant messages per session
	msgs := map[string]int64{}
	projOf := map[string]string{}
	projDir := filepath.Join(base, "projects")
	for _, f := range walkFiles(projDir, ".jsonl") {
		if !strings.Contains(f, "agent-transcripts") {
			continue
		}
		tid := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		var n int64
		readJSONL(f, func(line string) {
			d := parseObj(line)
			if d == nil {
				return
			}
			r := str(d["role"])
			if r == "user" || r == "assistant" {
				n++
			}
		})
		msgs[tid] += n
		rel, err := filepath.Rel(projDir, f)
		if err == nil {
			parts := strings.Split(rel, string(filepath.Separator))
			folder := parts[0]
			if i := strings.LastIndex(folder, "-"); i >= 0 {
				projOf[tid] = folder[i+1:]
			}
		}
	}
	seen := map[string]bool{}
	for _, id := range dirsOf(sessDir) {
		m := metas[id]
		if m == nil || seen[id] {
			continue
		}
		seen[id] = true
		added := res.addEvent(m.created, "session", sp(id), m.title)
		if m.updated != nil {
			res.addTouch(m.updated, id)
			if m.created != nil && dayOf(*m.updated) != dayOf(*m.created) {
				res.addEvent(m.updated, "update", nil, "")
			}
		}
		if added {
			p := m.proj
			if p == "" {
				p = projOf[id]
			}
			if p != "" {
				res.projects.add(p, 1)
			}
			// 消息本身没有逐条时间戳，按会话最后更新时间归属
			at := m.updated
			if at == nil {
				at = m.created
			}
			for k := int64(0); k < msgs[id]; k++ {
				res.addEvent(at, "msg", nil, "")
			}
		}
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 ~/.grok/agent-host-daemon 会话元数据与转录（消息无逐条时间戳，按会话时间归属；本地未记录 Token）"
}

// ---------------------------------------------------------------- Orca
func scanOrca(res *toolResult) {
	var db string
	for _, d := range appSupportDirs() {
		p := filepath.Join(d, "orca", "agent-session-domain.db")
		if exists(p) {
			db = p
		}
		if exists(filepath.Join(d, "orca")) {
			res.installed = true
		}
	}
	if exists(filepath.Join(HOME, ".orca")) || exists("/Applications/Orca.app") {
		res.installed = true
	}
	if db == "" {
		return
	}
	conn := openRO(db)
	if conn == nil {
		return
	}
	defer conn.Close()
	if tableExists(conn, "agent_session_records") {
		for _, row := range queryRows(conn, "select session_id, record_json from agent_session_records") {
			d := obj(jloads(row["record_json"]))
			if d == nil {
				continue
			}
			sid := toStringAny(row["session_id"])
			dt := toLocal(d["createdAt"])
			title := str(d["conversationName"])
			added := res.addEvent(dt, "session", sp(sid), title)
			if up := toLocal(d["updatedAt"]); up != nil {
				res.addTouch(up, sid)
			}
			if added {
				if p := projectName(str(d["launchDirectory"])); p != "" {
					res.projects.add(p, 1)
				}
			}
		}
	}
	if tableExists(conn, "journal_items") {
		cols := columns(conn, "journal_items")
		if has(cols, "payload_json") {
			for _, row := range queryRows(conn, "select session_id, kind, message_role, payload_json from journal_items where kind='message' and message_role in ('user','assistant')") {
				p := obj(jloads(row["payload_json"]))
				var dt *time.Time
				if p != nil {
					dt = toLocal(p["observedAt"])
				}
				res.addEvent(dt, "msg", nil, "")
				if dt != nil {
					res.addTouch(dt, toStringAny(row["session_id"]))
				}
			}
		}
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 Orca 本地会话库（Orca 调用的 Codex / Cursor 等底层记录可能同时计入对应工具）"
}

// ---------------------------------------------------------------- Marvis
func scanMarvis(res *toolResult) {
	var roots []string
	for _, d := range appSupportDirs() {
		roots = append(roots, filepath.Join(d, "com.tencent.mac.marvis"), filepath.Join(d, "marvis"), filepath.Join(d, "Marvis"))
	}
	roots = append(roots, filepath.Join(HOME, ".marvis"))
	var dbs []string
	for _, r := range roots {
		if exists(r) {
			res.installed = true
		}
		for _, u := range dirsOf(filepath.Join(r, "MarvisData", "User")) {
			p := filepath.Join(r, "MarvisData", "User", u, "database", "data.db")
			if exists(p) {
				dbs = append(dbs, p)
			}
		}
	}
	if exists("/Applications/Marvis.app") {
		res.installed = true
	}
	for _, db := range dbs {
		conn := openRO(db)
		if conn == nil {
			continue
		}
		func() {
			defer conn.Close()
			if tableExists(conn, "conversations") {
				for _, row := range queryRows(conn, "select conversation_id, created_at, updated_at, title from conversations") {
					cid := toStringAny(row["conversation_id"])
					title, _ := row["title"].(string)
					res.addEvent(toLocal(row["created_at"]), "session", sp(db+"|"+cid), title)
					if up := toLocal(row["updated_at"]); up != nil {
						res.addTouch(up, db+"|"+cid)
					}
				}
			}
			if tableExists(conn, "messages") {
				for _, row := range queryRows(conn, "select conversation_id, role, created_at from messages where role in ('user','assistant')") {
					dt := toLocal(row["created_at"])
					res.addEvent(dt, "msg", nil, "")
					if dt != nil {
						res.addTouch(dt, db+"|"+toStringAny(row["conversation_id"]))
					}
				}
			}
			if tableExists(conn, "llm_token_usage") {
				for _, row := range queryRows(conn, "select model_id, input_tokens, output_tokens, thinking_tokens, cached_tokens, total_tokens, created_at, usage_date from llm_token_usage") {
					dt := toLocal(row["created_at"])
					if dt == nil {
						if d, ok := parseDate(row["usage_date"]); ok {
							t := dayTime(d, 12, 0)
							dt = &t
						}
					}
					if dt == nil || dt.Year() != YEAR {
						continue
					}
					i := toInt(row["input_tokens"])
					o := toInt(row["output_tokens"])
					th := toInt(row["thinking_tokens"])
					ca := toInt(row["cached_tokens"])
					tot := toInt(row["total_tokens"])
					if tot == 0 {
						tot = i + o
					}
					res.tokens.add("input", i)
					res.tokens.add("output", o)
					res.tokens.add("reasoning", th)
					res.tokens.add("cache_read", ca)
					res.tokens.add("total", tot)
					res.dayTokens[dayOf(*dt)] += tot
					if m := str(row["model_id"]); m != "" {
						res.modelsTokens.add(m, tot)
						res.modelsCalls.add(m, 1)
					}
				}
			}
		}()
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自 Marvis 本地会话数据库与 llm_token_usage 用量记录"
}

// ---------------------------------------------------------------- 千问 (QwenWork)
func scanQwen(res *toolResult) {
	var dbs []string
	for _, d := range appSupportDirs() {
		for _, n := range []string{"QwenWorkCN", "QwenWork", "Qianwen", "QianwenWork"} {
			p := filepath.Join(d, n)
			if exists(p) && (n == "QwenWorkCN" || n == "QwenWork") {
				res.installed = true
			}
			db := filepath.Join(p, "data", "agents.db")
			if exists(db) {
				dbs = append(dbs, db)
			}
		}
	}
	if exists(filepath.Join(HOME, ".qwenworkcn")) {
		res.installed = true
	}
	for _, db := range dbs {
		conn := openRO(db)
		if conn == nil {
			continue
		}
		func() {
			defer conn.Close()
			if !tableExists(conn, "chats") || !tableExists(conn, "messages") {
				return
			}
			for _, row := range queryRows(conn, "select id, name, created_at, updated_at, worktree_path from chats") {
				id := toStringAny(row["id"])
				title, _ := row["name"].(string)
				added := res.addEvent(toLocal(row["created_at"]), "session", sp(db+"|"+id), title)
				if up := toLocal(row["updated_at"]); up != nil {
					res.addTouch(up, db+"|"+id)
				}
				if added {
					if p := projectName(str(row["worktree_path"])); p != "" {
						res.projects.add(p, 1)
					}
				}
			}
			cols := columns(conn, "messages")
			mq := "select chat_id, role, created_at, '{}' as metadata from messages where role in ('user','assistant')"
			if has(cols, "metadata") {
				mq = "select chat_id, role, created_at, metadata from messages where role in ('user','assistant')"
			}
			for _, row := range queryRows(conn, mq) {
				dt := toLocal(row["created_at"])
				res.addEvent(dt, "msg", nil, "")
				if dt != nil {
					res.addTouch(dt, db+"|"+toStringAny(row["chat_id"]))
					if str(row["role"]) == "assistant" {
						if md := obj(jloads(row["metadata"])); md != nil && dt.Year() == YEAR {
							if m := str(md["modelId"]); m != "" {
								res.modelsCalls.add(m, 1)
							}
						}
					}
				}
			}
		}()
	}
	res.hasHistory = len(res.sessions) > 0 || len(res.events) > 0
	if res.hasHistory {
		res.installed = true
	}
	res.note = "来自千问工作台（QwenWork）本地 agents.db 会话与消息记录（本地未记录 Token）"
}
