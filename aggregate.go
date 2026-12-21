package main

import (
	"fmt"
	"math/rand"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type topicRule struct {
	topic string
	kws   []string
}

var topicRules = []topicRule{
	{"前端页面 / UI", []string{"react", "vue", "前端", "页面", "ui", "css", "组件", "样式", "html", "界面", "frontend", "tailwind"}},
	{"Bug 排查与修复", []string{"bug", "修复", "报错", "错误", "fix", "排查", "异常", "失败", "崩溃", "问题"}},
	{"后端 / API 服务", []string{"api", "后端", "接口", "服务", "server", "backend", "fastapi", "spring", "node"}},
	{"部署与工程运维", []string{"部署", "deploy", "docker", "运维", "nginx", "ci", "构建", "build", "环境", "安装", "配置"}},
	{"数据与数据库", []string{"数据库", "sql", "database", "数据", "milvus", "redis", "mysql", "postgres"}},
	{"AI / Agent 开发", []string{"agent", "llm", "模型", "prompt", "提示词", "智能体", "rag", "mcp", "ai"}},
	{"文档与方案", []string{"文档", "prd", "方案", "需求", "doc", "readme", "报告", "总结", "ppt"}},
	{"测试与重构", []string{"测试", "test", "重构", "refactor", "单测", "优化"}},
	{"3D / 可视化", []string{"3d", "可视化", "图表", "chart", "blender", "three", "可视化"}},
	{"脚本与自动化", []string{"脚本", "script", "自动化", "批处理", "爬虫", "python"}},
}

var topicRe = map[string]*regexp.Regexp{}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 127 {
			return false
		}
	}
	return true
}

type topicCount struct {
	Topic string`json:"topic"`
	Count int64 `json:"count"`
}

func classifyTopics(titles []string) ([]topicCount, int) {
	c := newCounter()
	n := 0
	for _, t := range titles {
		if t == "" {
			continue
		}
		n++
		low := strings.ToLower(t)
		for _, tr := range topicRules {
			for _, kw := range tr.kws {
				hit := false
				if isASCII(kw) {
					re, ok := topicRe[kw]
					if !ok {
						re = regexp.MustCompile("(^|[^a-z])" + regexp.QuoteMeta(kw) + "([^a-z]|$)")
						topicRe[kw] = re
					}
					hit = re.MatchString(low)
				} else {
					hit = strings.Contains(low, kw)
				}
				if hit {
					c.add(tr.topic, 1)
					break
				}
			}
		}
	}
	out := []topicCount{}
	for i, kv := range c.mostCommon() {
		if i >= 8 {
			break
		}
		out = append(out, topicCount{kv.k, kv.v})
	}
	return out, n
}

func daysBetween(a, b string) int {
	ta, _ := time.Parse("2006-01-02", a)
	tb, _ := time.Parse("2006-01-02", b)
	return int(tb.Sub(ta).Hours()/24 + 0.5)
}

func longestStreak(days map[string]bool) (int, string, string) {
	if len(days) == 0 {
		return 0, "", ""
	}
	var ds []string
	for d := range days {
		ds = append(ds, d)
	}
	sort.Strings(ds)
	best, cur := 1, 1
	bs, be := ds[0], ds[0]
	cs := ds[0]
	for i := 1; i < len(ds); i++ {
		if daysBetween(ds[i-1], ds[i]) == 1 {
			cur++
		} else {
			cur = 1
			cs = ds[i]
		}
		if cur > best {
			best, bs, be = cur, cs, ds[i]
		}
	}
	return best, bs, be
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func yi(n int64) string {
	s := fmt.Sprintf("%.2f", float64(n)/1e8)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

type personaCandidate struct {
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

type personaOut struct {
	Title      string             `json:"title"`
	Desc       string             `json:"desc"`
	Candidates []personaCandidate `json:"candidates"`
	Picked     []personaCandidate `json:"picked"`
}

// personaTopicShort 清洗技术主题名，得到适合放进「XXX砖家」的短词。
func personaTopicShort(t string) string {
	t = strings.TrimSpace(t)
	for _, sep := range []string{"/"} {
		if i := strings.Index(t, sep); i > 0 {
			t = strings.TrimSpace(t[:i])
		}
	}
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(t, "与修复"), "服务"))
	if t == "" {
		return ""
	}
	r := []rune(t)
	if len(r) > 8 {
		r = r[:8]
	}
	return string(r)
}

// buildPersona 生成 12 个称号候选，全部无门槛进入统一随机池，随机打乱；
// 默认 title/desc 取打乱后的第 1 条，picked 为打乱后的前 3 条（前端每次展示 3 个）。
func buildPersona(S map[string]any) personaOut {
	tot, _ := S["totals"].(map[string]any)
	var tokens int64
	var tools int
	if tot != nil {
		switch v := tot["tokens_total"].(type) {
		case int64:
			tokens = v
		case float64:
			tokens = int64(v)
		}
		switch v := tot["tools_installed_total"].(type) {
		case int:
			tools = v
		case float64:
			tools = int(v)
		}
	}

	computeTitle := "算力架构指挥官"
	computeDesc := "在模型、工具与需求之间排兵布阵，把想法稳稳推进成能跑的成果。"
	if tokens >= 1e8 {
		computeTitle = yi(tokens) + " 亿算力架构指挥官"
		computeDesc = "调度 " + yi(tokens) + " 亿 Tokens，把一个个想法推进成能运行的成果。"
	}
	agentTitle := "赛博包工头"
	agentDesc := "AI 搭档随叫随到，活派得明白，进度盯得紧，交付从不含糊。"
	if tools > 0 {
		agentTitle = fmt.Sprintf("管辖 %d 个 Agent 的赛博包工头", tools)
		agentDesc = fmt.Sprintf("手底下 %d 个 AI 搭档各就各位，活派得明白，进度盯得紧。", tools)
	}

	cands := []personaCandidate{
		{"未来可期的 Vibe 新星", "每一次打开编辑器，都是下一段故事的开头，灵感正在路上。"},
		{computeTitle, computeDesc},
		{"硅基文明首席翻译官", "把人类的含糊需求，翻译成模型听得懂、机器跑得通的指令。"},
		{"多模型舰队掌舵者", "在众多模型之间稳住方向，该快则快，该细则细，一路不偏航。"},
		{"YES！资深开发砖家", "需求来了先应一声 YES，再把它拆开、跑通、交付，行动力拉满。"},
		{agentTitle, agentDesc},
		{"上下文窗口里的拾荒者", "从长长的上下文里捡回关键线索，拼出下一步该怎么走。"},
		{"模型幻觉打假办常务副主任", "模型说得再像真的，也要亲手跑一遍、对一遍，绝不轻信。"},
		{"概率云资深观测者", "看着下一个 token 的概率云起落，在不确定里挑出最顺的路。"},
		{"千亿参数驯化首席官", "把千亿参数的脾气摸得门儿清，让它老老实实按你的节奏干活。"},
		{"混合专家路由调度官", "哪个专家擅长哪件事，心里有数，每次路由都指得准准的。"},
		{"赛博社区超级会员", "这一年的 AI 协作，早已办成赛博社区的长期会员，续费意愿强烈。"},
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rng.Shuffle(len(cands), func(i, j int) { cands[i], cands[j] = cands[j], cands[i] })
	var valid [][3]int
	for i := 0; i < len(cands); i++ {
		for j := i + 1; j < len(cands); j++ {
			for k := j + 1; k < len(cands); k++ {
				guan, zhe := 0, 0
				for _, idx := range [3]int{i, j, k} {
					if strings.HasSuffix(cands[idx].Title, "官") {
						guan++
					}
					if strings.HasSuffix(cands[idx].Title, "者") {
						zhe++
					}
				}
				if guan <= 1 && zhe <= 1 {
					valid = append(valid, [3]int{i, j, k})
				}
			}
		}
	}
	var picked []personaCandidate
	if len(valid) > 0 {
		trio := valid[rng.Intn(len(valid))]
		picked = []personaCandidate{cands[trio[0]], cands[trio[1]], cands[trio[2]]}
		rng.Shuffle(len(picked), func(i, j int) { picked[i], picked[j] = picked[j], picked[i] })
	} else {
		picked = append([]personaCandidate{}, cands[:3]...)
	}
	return personaOut{Title: picked[0].Title, Desc: picked[0].Desc, Candidates: cands, Picked: picked}
}

type toolEvent struct {
	dt   time.Time
	kind string
	tool string
}

type toolOut struct {
	Name            string        `json:"name"`
	Category        string        `json:"category"`
	HasHistory      bool          `json:"has_history"`
	Sessions        int           `json:"sessions"`
	Messages        int64         `json:"messages"`
	ActiveDays      int           `json:"active_days"`
	Earliest        any           `json:"earliest"`
	Latest          any           `json:"latest"`
	AllTimeEarliest any           `json:"all_time_earliest"`
	Tokens          map[string]int64`json:"tokens"`
	Extra           map[string]any`json:"extra"`
	Note            string        `json:"note"`
}

func nightKey(dt time.Time) int {
	mins := dt.Hour()*60 + dt.Minute()
	if dt.Hour() < 5 {
		return mins + 24*60
	}
	return mins
}

func aggregate(results []*toolResult, others []otherTool, ollama ollamaResult) map[string]any {
	var allEvents []toolEvent
	for _, r := range results {
		for _, e := range r.events {
			allEvents = append(allEvents, toolEvent{e.dt, e.kind, r.name})
		}
	}
	days := map[string]bool{}
	for _, e := range allEvents {
		if e.dt.Year() == YEAR {
			days[dayOf(e.dt)] = true
		}
	}
	activeDays := len(days)
	streak, ss, se := longestStreak(days)
	earliest, latest := "", ""
	for d := range days {
		if earliest == "" || d < earliest {
			earliest = d
		}
		if latest == "" || d > latest {
			latest = d
		}
	}
	var allTimeEarliest *time.Time
	for _, r := range results {
		if r.allTimeEarliest != nil && (allTimeEarliest == nil || r.allTimeEarliest.Before(*allTimeEarliest)) {
			allTimeEarliest = r.allTimeEarliest
		}
	}

	hourCounts := make([]int, 24)
	weekdayCounts := make([]int, 7)
	monthOrder := []string{}
	monthCounts := map[string]int{}
	for m := 1; m <= 12; m++ {
		k := fmt.Sprintf("%d-%02d", YEAR, m)
		monthOrder = append(monthOrder, k)
		monthCounts[k] = 0
	}
	var lateEvents []toolEvent
	var morning []toolEvent
	for _, e := range allEvents {
		if e.dt.Year() != YEAR || e.kind == "daymark" {
			continue
		}
		hourCounts[e.dt.Hour()]++
		weekdayCounts[(int(e.dt.Weekday())+6)%7]++
		monthCounts[fmt.Sprintf("%d-%02d", YEAR, e.dt.Month())]++
		if e.dt.Hour() >= 23 || e.dt.Hour() < 5 {
			lateEvents = append(lateEvents, e)
		}
		if e.dt.Hour() >= 5 && e.dt.Hour() < 10 {
			morning = append(morning, e)
		}
	}
	sumMonths := 0
	for _, v := range monthCounts {
		sumMonths += v
	}
	if sumMonths == 0 {
		for _, r := range results {
			for d, c := range r.dayMsgs {
				if yearOfDay(d) == YEAR {
					monthCounts[d[:7]] += int(c)
				}
			}
		}
	}

	var latestNight any
	if len(lateEvents) > 0 {
		best := lateEvents[0]
		for _, e := range lateEvents[1:] {
			if nightKey(e.dt) > nightKey(best.dt) {
				best = e
			}
		}
		latestNight = map[string]any{"date": dayOf(best.dt), "time": best.dt.Format("15:04"), "tool": best.tool,
			"is_after_midnight": best.dt.Hour() < 5}
	}
	lateDays := map[string]bool{}
	for _, e := range lateEvents {
		lateDays[dayOf(e.dt.Add(-5*time.Hour))] = true
	}
	var earliestMorning any
	if len(morning) > 0 {
		best := morning[0]
		for _, e := range morning[1:] {
			if e.dt.Hour()*60+e.dt.Minute() < best.dt.Hour()*60+best.dt.Minute() {
				best = e
			}
		}
		earliestMorning = map[string]any{"date": dayOf(best.dt), "time": best.dt.Format("15:04"), "tool": best.tool}
	}

	dayTokens := map[string]int64{}
	var dayTokensOrder []string
	dayMsgs := map[string]int64{}
	daySessions := map[string]map[string]bool{}
	addDS := func(d, s string) {
		if _, ok := daySessions[d]; !ok {
			daySessions[d] = map[string]bool{}
		}
		daySessions[d][s] = true
	}
	for _, r := range results {
		for d, v := range r.dayTokens {
			if _, ok := dayTokens[d]; !ok {
				dayTokensOrder = append(dayTokensOrder, d)
			}
			dayTokens[d] += v
		}
		for d, v := range r.dayMsgs {
			dayMsgs[d] += v
		}
		for d, s := range r.daySessions {
			for x := range s {
				addDS(d, r.name+":"+x)
			}
		}
	}
	sort.Strings(dayTokensOrder)
	var peakTokenDay any
	if len(dayTokens) > 0 {
		bd := dayTokensOrder[0]
		for _, d := range dayTokensOrder {
			if dayTokens[d] > dayTokens[bd] {
				bd = d
			}
		}
		if dayTokens[bd] > 0 {
			peakTokenDay = map[string]any{"date": bd, "tokens": dayTokens[bd], "sessions": len(daySessions[bd])}
		}
	}
	var peakActivityDay any
	candSet := map[string]bool{}
	for d := range dayMsgs {
		candSet[d] = true
	}
	for d := range daySessions {
		candSet[d] = true
	}
	var cand []string
	for d := range candSet {
		cand = append(cand, d)
	}
	sort.Strings(cand)
	maxCand := int64(0)
	bd := ""
	for _, d := range cand {
		if bd == "" || dayMsgs[d] > maxCand {
			bd = d
			maxCand = dayMsgs[d]
		}
	}
	if len(cand) > 0 && maxCand > 0 {
		peakActivityDay = map[string]any{"date": bd, "messages": maxCand, "sessions": len(daySessions[bd])}
	} else if len(daySessions) > 0 {
		var ks []string
		for d := range daySessions {
			ks = append(ks, d)
		}
		sort.Strings(ks)
		best := ks[0]
		for _, d := range ks {
			if len(daySessions[d]) > len(daySessions[best]) {
				best = d
			}
		}
		peakActivityDay = map[string]any{"date": best, "messages": 0, "sessions": len(daySessions[best])}
	}

	toolsOut := []toolOut{}
	for _, r := range results {
		if !(r.installed || r.hasHistory) {
			continue
		}
		ds := map[string]bool{}
		for _, e := range r.events {
			if e.dt.Year() == YEAR {
				ds[dayOf(e.dt)] = true
			}
		}
		var mn, mx string
		for d := range ds {
			if mn == "" || d < mn {
				mn = d
			}
			if mx == "" || d > mx {
				mx = d
			}
		}
		var ate any
		if r.allTimeEarliest != nil {
			ate = dayOf(*r.allTimeEarliest)
		}
		tk := map[string]int64{}
		for _, k := range []string{"input", "output", "cache_read", "cache_write", "reasoning", "total"} {
			tk[k] = r.tokens.get(k)
		}
		toolsOut = append(toolsOut, toolOut{
			Name: r.name, Category: r.category, HasHistory: r.hasHistory, Sessions: len(r.sessions), Messages: r.messages,
			ActiveDays: len(ds), Earliest: nilIfEmpty(mn), Latest: nilIfEmpty(mx), AllTimeEarliest: ate,
			Tokens: tk, Extra: r.extra, Note: r.note,
		})
	}
	sort.SliceStable(toolsOut, func(i, j int) bool {
		a, b := toolsOut[i], toolsOut[j]
		if a.Sessions != b.Sessions {
			return a.Sessions > b.Sessions
		}
		if a.Messages != b.Messages {
			return a.Messages > b.Messages
		}
		return a.ActiveDays > b.ActiveDays
	})

	histNames := map[string]bool{}
	for _, t := range toolsOut {
		histNames[t.Name] = true
	}
	otherOut := []otherTool{}
	strip := func(s string) string { return strings.ReplaceAll(s, " 桌面版", "") }
	for _, o := range others {
		base := strip(o.Name)
		if histNames[base] || histNames[o.Name] {
			continue
		}
		dup := false
		for _, x := range otherOut {
			if strip(x.Name) == base {
				dup = true
			}
		}
		if dup {
			continue
		}
		if strings.HasSuffix(o.Name, " 桌面版") {
			otherOut = append(otherOut, otherTool{base, o.Category})
		} else {
			otherOut = append(otherOut, o)
		}
	}
	if ollama.Installed && !histNames["Ollama"] {
		hasO := false
		for _, o := range otherOut {
			if strings.HasPrefix(o.Name, "Ollama") {
				hasO = true
			}
		}
		if !hasO {
			otherOut = append(otherOut, otherTool{"Ollama", "本地大模型运行时"})
		}
	}

	var tokensTotal, messagesTotal int64
	sessionsTotal := 0
	tokSplit := map[string]int64{}
	for _, t := range toolsOut {
		tokensTotal += t.Tokens["total"]
		sessionsTotal += t.Sessions
		messagesTotal += t.Messages
		for _, k := range []string{"input", "output", "cache_read", "cache_write", "reasoning"} {
			tokSplit[k] += t.Tokens[k]
		}
	}

	modelTokens := newCounter()
	modelCalls := newCounter()
	for _, r := range results {
		for _, kv := range r.modelsTokens.ordered() {
			modelTokens.add(kv.k, kv.v)
		}
		for _, kv := range r.modelsCalls.ordered() {
			modelCalls.add(kv.k, kv.v)
		}
	}
	type mTok struct {
		Model string`json:"model"`
		Total int64 `json:"total"`
		Calls int64 `json:"calls"`
	}
	type mCall struct {
		Model string`json:"model"`
		Calls int64 `json:"calls"`
		Total int64 `json:"total"`
	}
	modelsByTokens := []mTok{}
	for _, kv := range modelTokens.mostCommon() {
		if kv.v > 0 && kv.k != "<synthetic>" && kv.k != "unknown" {
			modelsByTokens = append(modelsByTokens, mTok{kv.k, kv.v, modelCalls.get(kv.k)})
		}
	}
	modelsByCalls := []mCall{}
	for _, kv := range modelCalls.mostCommon() {
		if kv.v > 0 {
			modelsByCalls = append(modelsByCalls, mCall{kv.k, kv.v, modelTokens.get(kv.k)})
		}
	}
	allModels := []string{}
	inAll := func(m string) bool {
		for _, x := range allModels {
			if x == m {
				return true
			}
		}
		return false
	}
	for _, x := range modelsByTokens {
		if !inAll(x.Model) && x.Model != "<synthetic>" && x.Model != "unknown" {
			allModels = append(allModels, x.Model)
		}
	}
	for _, x := range modelsByCalls {
		if !inAll(x.Model) && x.Model != "<synthetic>" && x.Model != "unknown" {
			allModels = append(allModels, x.Model)
		}
	}
	for _, m := range ollama.Models {
		lab := m.Name + "（本地）"
		if !inAll(lab) {
			allModels = append(allModels, lab)
		}
	}

	projects := newCounter()
	var titles []string
	for _, r := range results {
		for _, kv := range r.projects.ordered() {
			if kv.v > 0 {
				projects.add(kv.k, kv.v)
			}
		}
		titles = append(titles, r.titles...)
	}
	topics, nTitles := classifyTopics(titles)

	loggedTools := []toolOut{}
	for _, t := range toolsOut {
		if t.HasHistory {
			loggedTools = append(loggedTools, t)
		}
	}
	installedTotal := len(toolsOut) + len(otherOut)
	var longest *toolOut
	ateStr := func(t toolOut) string {
		if s, ok := t.AllTimeEarliest.(string); ok && s != "" {
			return s
		}
		return "9999"
	}
	for i := range loggedTools {
		t := &loggedTools[i]
		if longest == nil || t.ActiveDays > longest.ActiveDays || (t.ActiveDays == longest.ActiveDays && ateStr(*t) > ateStr(*longest)) {
			longest = t
		}
	}
	if longest != nil && longest.ActiveDays == 0 {
		longest = nil
	}
	var topSessions *toolOut
	if len(loggedTools) > 0 && loggedTools[0].Sessions > 0 {
		topSessions = &loggedTools[0]
	}
	var aiLines int64
	for _, t := range toolsOut {
		if t.Name == "Cursor" {
			aiLines = toInt(t.Extra["ai_lines"])
		}
	}
	spanDays := 0
	if earliest != "" && latest != "" {
		spanDays = daysBetween(earliest, latest) + 1
	}
	yearDays := 365
	if YEAR%4 == 0 && (YEAR%100 != 0 || YEAR%400 == 0) {
		yearDays = 366
	}
	platform := runtimeGOOSName()
	var ate any
	if allTimeEarliest != nil {
		ate = dayOf(*allTimeEarliest)
	}
	mc := orderedMap{}
	for _, k := range monthOrder {
		mc = append(mc, kvAny{k, monthCounts[k]})
	}
	if len(modelsByTokens) > 12 {
		modelsByTokens = modelsByTokens[:12]
	}
	if len(modelsByCalls) > 12 {
		modelsByCalls = modelsByCalls[:12]
	}
	if len(allModels) > 16 {
		allModels = allModels[:16]
	}
	type projOut struct {
		Name     string`json:"name"`
		Sessions int64 `json:"sessions"`
	}
	projectsTop := []projOut{}
	for i, kv := range projects.mostCommon() {
		if i >= 8 {
			break
		}
		projectsTop = append(projectsTop, projOut{kv.k, kv.v})
	}

	S := map[string]any{
		"generated_at": time.Now().Format("2006-01-02 15:04"),
		"year":         YEAR,
		"platform":     platform,
		"range": map[string]any{
			"earliest":          nilIfEmpty(earliest),
			"latest":            nilIfEmpty(latest),
			"all_time_earliest": ate,
			"active_days":       activeDays,
			"active_pct":        pyRound(float64(activeDays)*100.0/float64(yearDays), 1),
			"longest_streak":    streak,
			"streak_start":      nilIfEmpty(ss),
			"streak_end":        nilIfEmpty(se),
			"span_days":         spanDays,
		},
		"totals": map[string]any{
			"tools_installed_total": installedTotal,
			"tools_with_history":    len(loggedTools),
			"sessions":              sessionsTotal,
			"messages":              messagesTotal,
			"tokens_total":          tokensTotal,
			"tokens_split":          tokSplit,
		},
		"tools":            toolsOut,
		"other_tools":      otherOut,
		"ollama":           ollama,
		"models_by_tokens": modelsByTokens,
		"models_by_calls":  modelsByCalls,
		"all_models":       allModels,
		"rhythm":           map[string]any{"hour_counts": hourCounts, "weekday_counts": weekdayCounts, "month_counts": mc},
		"night": map[string]any{
			"late_night_events_count": len(lateEvents),
			"late_night_days_count":   len(lateDays),
			"latest_night":            latestNight,
			"earliest_morning":        earliestMorning,
		},
		"peaks":           map[string]any{"peak_token_day": peakTokenDay, "peak_activity_day": peakActivityDay},
		"projects_top":    projectsTop,
		"topics":          topics,
		"titles_analyzed": nTitles,
	}
	hl := map[string]any{
		"longest_tool":       nil,
		"longest_tool_days":  0,
		"longest_tool_since": nil,
		"top_sessions_tool":  nil,
		"top_sessions_count": 0,
		"top_model":          nil,
		"ai_lines":           aiLines,
	}
	if longest != nil {
		hl["longest_tool"] = longest.Name
		hl["longest_tool_days"] = longest.ActiveDays
		hl["longest_tool_since"] = longest.AllTimeEarliest
	}
	if topSessions != nil {
		hl["top_sessions_tool"] = topSessions.Name
		hl["top_sessions_count"] = topSessions.Sessions
	}
	if len(modelsByTokens) > 0 {
		hl["top_model"] = modelsByTokens[0].Model
	} else if len(modelsByCalls) > 0 {
		hl["top_model"] = modelsByCalls[0].Model
	}
	S["highlights"] = hl
	yearTop := ""
	if topSessions != nil {
		yearTop = topSessions.Name
	}
	S["recent_30d"] = buildRecent30d(results, yearTop, time.Now())
	S["persona"] = buildPersona(S)
	return S
}

var _ = strconv.Itoa
