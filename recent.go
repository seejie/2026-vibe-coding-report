package main

import (
	"fmt"
	"sort"
	"time"
)

type recentTool struct {
	Name       string `json:"name"`
	Sessions   int    `json:"sessions"`
	Messages   int64  `json:"messages"`
	ActiveDays int    `json:"active_days"`
	Tokens     int64  `json:"tokens"`
	LastUsed   string `json:"last_used"`
	SharePct   float64 `json:"share_pct"`
}

func buildRecent30d(results []*toolResult, yearTop string, now time.Time) map[string]any {
	startT := now.AddDate(0, 0, -30)
	startDay := dayOf(startT)
	endDay := dayOf(now)
	inWin := func(dt time.Time) bool {
		return !dt.Before(startT) && !dt.After(now)
	}
	inWinDay := func(d string) bool { return d >= startDay && d <= endDay }

	var tools []recentTool
	allDays := map[string]bool{}
	var totalSessions int
	var totalMessages, totalTokens int64
	for _, r := range results {
		if !r.hasHistory {
			continue
		}
		days := map[string]bool{}
		sess := map[string]bool{}
		var msgs int64
		last := ""
		mark := func(d string) {
			days[d] = true
			allDays[d] = true
			if d > last {
				last = d
			}
		}
		daymarkDays := map[string]bool{}
		for _, e := range r.events {
			if !inWin(e.dt) {
				continue
			}
			d := dayOf(e.dt)
			mark(d)
			if e.kind == "msg" {
				msgs++
			}
			if e.kind == "daymark" {
				daymarkDays[d] = true
			}
		}
		for d := range daymarkDays {
			msgs += r.dayMsgs[d]
		}
		for _, t := range r.touch {
			if inWin(t.dt) {
				sess[t.sid] = true
				mark(dayOf(t.dt))
			}
		}
		for d, set := range r.daySessions {
			if !inWinDay(d) {
				continue
			}
			for sid := range set {
				if len(sid) >= 6 && sid[:6] == "cache-" {
					sess[sid] = true
				}
			}
			if len(set) > 0 {
				mark(d)
			}
		}
		var toks int64
		for d, v := range r.dayTokens {
			if inWinDay(d) && v > 0 {
				toks += v
				mark(d)
			}
		}
		if len(days) == 0 && len(sess) == 0 && msgs == 0 && toks == 0 {
			continue
		}
		ns := len(sess)
		if ns == 0 && len(days) > 0 {
			// 没有会话 id 可用时，以活跃记录兜底（至少 1 场）
			ns = 0
		}
		tools = append(tools, recentTool{Name: r.name, Sessions: ns, Messages: msgs, ActiveDays: len(days), Tokens: toks, LastUsed: last})
		totalSessions += ns
		totalMessages += msgs
		totalTokens += toks
	}
	sort.SliceStable(tools, func(i, j int) bool {
		a, b := tools[i], tools[j]
		if a.Sessions != b.Sessions {
			return a.Sessions > b.Sessions
		}
		if a.ActiveDays != b.ActiveDays {
			return a.ActiveDays > b.ActiveDays
		}
		if a.Messages != b.Messages {
			return a.Messages > b.Messages
		}
		return a.Tokens > b.Tokens
	})
	for i := range tools {
		if totalSessions > 0 {
			tools[i].SharePct = pyRound(float64(tools[i].Sessions)*100/float64(totalSessions), 1)
		} else if totalMessages > 0 {
			tools[i].SharePct = pyRound(float64(tools[i].Messages)*100/float64(totalMessages), 1)
		}
	}
	if tools == nil {
		tools = []recentTool{}
	}
	var fav any
	note := "最近 30 天还没在本地留下新的 AI 编码记录，随时准备开启下一波灵感"
	if len(tools) > 0 {
		f := tools[0].Name
		fav = f
		if yearTop != "" && f == yearTop {
			note = "和全年主力一致，是一如既往的顺手搭档"
		} else if yearTop != "" {
			note = fmt.Sprintf("近期新宠上位！全年会话冠军是 %s，但最近 30 天你最偏爱 %s", yearTop, f)
		} else {
			note = fmt.Sprintf("最近 30 天，%s 是你最常打开的 AI 搭档", f)
		}
	}
	return map[string]any{
		"start":          startDay,
		"end":            endDay,
		"days":           30,
		"favorite_tool":  fav,
		"tools":          tools,
		"total_sessions": totalSessions,
		"total_messages": totalMessages,
		"total_tokens":   totalTokens,
		"active_days":    len(allDays),
		"year_top_tool":  nilIfEmpty(yearTop),
		"trend_note":     note,
	}
}
