package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const YEAR = 2026

var HOME string

func init() {
	h, err := os.UserHomeDir()
	if err != nil {
		h, _ = os.Getwd()
	}
	HOME = h
}

// ---------------------------------------------------------------- paths
func envPath(name string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return ""
}

func appSupportDirs() []string {
	var dirs []string
	switch runtime.GOOS {
	case "darwin":
		dirs = append(dirs, filepath.Join(HOME, "Library", "Application Support"))
	case "windows":
		for _, k := range []string{"APPDATA", "LOCALAPPDATA"} {
			if p := envPath(k); p != "" {
				dirs = append(dirs, p)
			}
		}
		dirs = append(dirs, filepath.Join(HOME, "AppData", "Roaming"), filepath.Join(HOME, "AppData", "Local"))
	default:
		if p := envPath("XDG_CONFIG_HOME"); p != "" {
			dirs = append(dirs, p)
		} else {
			dirs = append(dirs, filepath.Join(HOME, ".config"))
		}
		if p := envPath("XDG_DATA_HOME"); p != "" {
			dirs = append(dirs, p)
		} else {
			dirs = append(dirs, filepath.Join(HOME, ".local", "share"))
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func exists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func firstExisting(paths []string) string {
	for _, p := range paths {
		if p != "" && exists(p) {
			return p
		}
	}
	return ""
}

func which(cmd string) bool {
	_, err := exec.LookPath(cmd)
	return err == nil
}

func listDir(p string) []string {
	ents, err := os.ReadDir(p)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func walkFiles(root string, suffix string) []string {
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(p, suffix) {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------- read-only sqlite
var (
	tempMu     sync.Mutex
	tempCopies []string
)

func sqliteURI(path string, ro bool) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p}
	s := u.String()
	if ro {
		s += "?mode=ro"
	}
	return s
}

func openRO(path string) *sql.DB {
	db, err := sql.Open("sqlite", sqliteURI(path, true))
	if err == nil {
		db.SetMaxOpenConns(1)
		var n string
		e := db.QueryRow("select name from sqlite_master limit 1").Scan(&n)
		if e == nil || e == sql.ErrNoRows {
			return db
		}
		db.Close()
	}
	tmp, err := os.MkdirTemp("", "vibe_ro_")
	if err != nil {
		return nil
	}
	dst := filepath.Join(tmp, filepath.Base(path))
	if copyFile(path, dst) != nil {
		os.RemoveAll(tmp)
		return nil
	}
	for _, suf := range []string{"-wal", "-shm"} {
		if exists(path + suf) {
			copyFile(path+suf, dst+suf)
		}
	}
	tempMu.Lock()
	tempCopies = append(tempCopies, tmp)
	tempMu.Unlock()
	db2, err := sql.Open("sqlite", sqliteURI(dst, false))
	if err != nil {
		return nil
	}
	db2.SetMaxOpenConns(1)
	return db2
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func cleanupTemp() {
	tempMu.Lock()
	defer tempMu.Unlock()
	for _, d := range tempCopies {
		os.RemoveAll(d)
	}
	tempCopies = nil
}

func tableExists(db *sql.DB, name string) bool {
	var x int
	err := db.QueryRow("select 1 from sqlite_master where type='table' and name=?", name).Scan(&x)
	return err == nil
}

func tableNames(db *sql.DB) []string {
	rows, err := db.Query("select name from sqlite_master where type='table'")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n sql.NullString
		if rows.Scan(&n) == nil {
			out = append(out, n.String)
		}
	}
	return out
}

func columns(db *sql.DB, table string) []string {
	rows, err := db.Query(fmt.Sprintf(`pragma table_info("%s")`, table))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var cid int
		var name string
		var typ, dflt any
		var notnull, pk any
		if rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk) == nil {
			out = append(out, name)
		}
	}
	return out
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// queryRows returns rows as maps of column -> value (nil, int64, float64, string, []byte)
func queryRows(db *sql.DB, q string, args ...any) []map[string]any {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if rows.Scan(ptrs...) != nil {
			continue
		}
		m := map[string]any{}
		for i, c := range cols {
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out
}

// ---------------------------------------------------------------- dynamic values
func asStr(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case []byte:
		return string(x), true
	}
	return "", false
}

func str(v any) string {
	s, _ := asStr(v)
	return s
}

func toInt(v any) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return 0
		}
		return int64(f)
	case string:
		return parseIntLoose(x)
	case []byte:
		return parseIntLoose(string(x))
	}
	return 0
}

func parseIntLoose(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func jloads(v any) any {
	if v == nil {
		return nil
	}
	s, ok := asStr(v)
	if !ok {
		return v
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil
	}
	return out
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// ---------------------------------------------------------------- time
var numRe = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

func fromUnixFloat(v float64) *time.Time {
	if v > 1e17 {
		v /= 1e9
	} else if v > 1e14 {
		v /= 1e6
	} else if v > 1e11 {
		v /= 1e3
	}
	if v <= 0 {
		return nil
	}
	sec := int64(v)
	nsec := int64((v - float64(sec)) * 1e9)
	t := time.Unix(sec, nsec).Local()
	return &t
}

func toLocal(ts any) *time.Time {
	if ts == nil {
		return nil
	}
	switch x := ts.(type) {
	case int64:
		return fromUnixFloat(float64(x))
	case float64:
		return fromUnixFloat(x)
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return nil
		}
		return fromUnixFloat(f)
	}
	s, ok := asStr(ts)
	if !ok {
		return nil
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if numRe.MatchString(s) {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil
		}
		return fromUnixFloat(f)
	}
	s2 := s
	if strings.HasSuffix(s2, "Z") {
		s2 = s2[:len(s2)-1] + "+00:00"
	}
	layouts := []string{
		"2006-01-02T15:04:05.999999999Z07:00",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02T15:04:05.999999999Z0700",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s2, time.Local); err == nil {
			t = t.Local()
			return &t
		}
	}
	return nil
}

func parseDate(s any) (string, bool) {
	str, ok := asStr(s)
	if !ok {
		return "", false
	}
	if len(str) > 10 {
		str = str[:10]
	}
	t, err := time.Parse("2006-01-02", str)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

func dayOf(t time.Time) string { return t.Format("2006-01-02") }

func dayTime(day string, h, m int) time.Time {
	t, _ := time.ParseInLocation("2006-01-02", day, time.Local)
	return time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, time.Local)
}

func yearOfDay(day string) int {
	if len(day) >= 4 {
		y, _ := strconv.Atoi(day[:4])
		return y
	}
	return 0
}

// ---------------------------------------------------------------- ordered counter
type ocounter struct {
	m     map[string]int64
	order []string
}

func newCounter() *ocounter { return &ocounter{m: map[string]int64{}} }

func (c *ocounter) add(k string, v int64) {
	if _, ok := c.m[k]; !ok {
		c.order = append(c.order, k)
	}
	c.m[k] += v
}

func (c *ocounter) set(k string, v int64) {
	if _, ok := c.m[k]; !ok {
		c.order = append(c.order, k)
	}
	c.m[k] = v
}

func (c *ocounter) get(k string) int64 { return c.m[k] }

type kv struct {
	k string
	v int64
}

// mostCommon: stable by first insertion (like Python Counter.most_common)
func (c *ocounter) mostCommon() []kv {
	out := make([]kv, 0, len(c.order))
	for _, k := range c.order {
		out = append(out, kv{k, c.m[k]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].v > out[j].v })
	return out
}

func comma(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
