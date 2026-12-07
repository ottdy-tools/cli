// Package tabs 는 DiaTabsCLI.app 이 낸 dump 를 탭 목록으로 펴고, 찾기·묶기·비교·Markdown 목록을 만든다.
package tabs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

type DumpTab struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Loading bool   `json:"loading"`
	Pinned  bool   `json:"pinned"`
	Focused bool   `json:"focused"`
}

type DumpProfile struct {
	Name string    `json:"name"`
	Tabs []DumpTab `json:"tabs"`
}

type DumpWindow struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	ActiveProfile string        `json:"activeProfile"`
	Minimized     bool          `json:"minimized"`
	Visible       bool          `json:"visible"`
	Zoomed        bool          `json:"zoomed"`
	Tabs          []DumpTab     `json:"tabs"`
	Profiles      []DumpProfile `json:"profiles"`
}

type Dump struct {
	Windows []DumpWindow `json:"windows"`
}

// Tab 은 list 가 내는 탭 한 줄이다. WindowIndex 는 맨 앞 창이 1 이고, Index 는 그 탭을 가져온 목록 안의 위치다.
type Tab struct {
	ID          string `json:"id"`
	Window      string `json:"window"`
	WindowIndex int    `json:"windowIndex"`
	Index       int    `json:"index"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Focused     bool   `json:"focused"`
	Pinned      bool   `json:"pinned"`
	Loading     bool   `json:"loading"`
	Profile     string `json:"profile"`
}

// Flatten 은 창마다 프로필 탭 목록을 먼저 모으고, 어느 프로필에도 없는 창 탭을 그 창의 활성 프로필로 붙인다.
// Dia 의 창 탭 목록은 활성 프로필의 탭뿐이기 때문이다. 같은 id 는 처음 나온 것만 둔다.
func Flatten(d Dump) []Tab {
	seen := map[string]bool{}
	out := []Tab{}
	add := func(w DumpWindow, wi int, profile string, list []DumpTab) {
		for i, t := range list {
			if seen[t.ID] {
				continue
			}
			seen[t.ID] = true
			out = append(out, Tab{ID: t.ID, Window: w.ID, WindowIndex: wi, Index: i + 1, Title: t.Title, URL: t.URL,
				Focused: t.Focused, Pinned: t.Pinned, Loading: t.Loading, Profile: profile})
		}
	}
	for i, w := range d.Windows {
		for _, p := range w.Profiles {
			add(w, i+1, p.Name, p.Tabs)
		}
		add(w, i+1, w.ActiveProfile, w.Tabs)
	}
	return out
}

// ProfileNames 는 모든 창의 프로필 이름을 겹침 없이 정렬해 낸다.
func ProfileNames(d Dump) []string {
	set := map[string]bool{}
	for _, w := range d.Windows {
		for _, p := range w.Profiles {
			set[p.Name] = true
		}
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func HasProfile(d Dump, name string) bool {
	for _, w := range d.Windows {
		for _, p := range w.Profiles {
			if p.Name == name {
				return true
			}
		}
	}
	return false
}

// WindowIndex 는 창 id 의 순서(맨 앞 창이 1)를 낸다. 없으면 0 이다.
func WindowIndex(d Dump, id string) int {
	for i, w := range d.Windows {
		if w.ID == id {
			return i + 1
		}
	}
	return 0
}

// Row 는 미리보기에 보이는 탭 한 줄이다.
func Row(t Tab) string {
	return fmt.Sprintf("%s\t%s\t창 %d #%d\t%s\t%s", t.ID, t.Profile, t.WindowIndex, t.Index, t.Title, t.URL)
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// Find 는 제목이나 주소에 검색어가 든 탭을 낸다. 영문 대소문자만 가리지 않는다.
func Find(ts []Tab, query string) []Tab {
	q := asciiLower(query)
	out := []Tab{}
	for _, t := range ts {
		if strings.Contains(asciiLower(t.Title), q) || strings.Contains(asciiLower(t.URL), q) {
			out = append(out, t)
		}
	}
	return out
}

// key 는 묶음 열쇠다. null 은 어떤 문자열보다 앞에 온다.
type key struct {
	null bool
	s    string
}

func (k key) less(o key) bool {
	if k.null != o.null {
		return k.null
	}
	return k.s < o.s
}

func (k key) value() any {
	if k.null {
		return nil
	}
	return k.s
}

type bucket[T any] struct {
	key   key
	items []T
}

// groupBy 는 열쇠 순으로 묶고, 묶음 안에서는 들어온 순서를 지킨다.
func groupBy[T any](items []T, keyOf func(T) key) []bucket[T] {
	var out []bucket[T]
	index := map[key]int{}
	for _, it := range items {
		k := keyOf(it)
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, bucket[T]{key: k})
		}
		out[i].items = append(out[i].items, it)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].key.less(out[j].key) })
	return out
}

type URLGroup struct {
	URL   string `json:"url"`
	Count int    `json:"count"`
	Tabs  []Tab  `json:"tabs"`
}

// Dupes 는 주소가 같은 탭을 묶어 많은 묶음부터, 같으면 주소 순으로 낸다.
func Dupes(ts []Tab) []URLGroup {
	out := []URLGroup{}
	for _, b := range groupBy(ts, func(t Tab) key { return key{s: t.URL} }) {
		if len(b.items) > 1 {
			out = append(out, URLGroup{URL: b.key.s, Count: len(b.items), Tabs: b.items})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].URL < out[j].URL
	})
	return out
}

type KeyGroup struct {
	Key   any   `json:"key"`
	Count int   `json:"count"`
	Tabs  []Tab `json:"tabs"`
}

var hostPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://(?:[^@/?#]*@)?([^:/?#]+)`)

// Host 는 주소의 호스트를 소문자로 낸다. about: 처럼 호스트가 없는 주소는 false 다.
func Host(url string) (string, bool) {
	m := hostPattern.FindStringSubmatch(url)
	if m == nil {
		return "", false
	}
	return asciiLower(m[1]), true
}

// GroupBy 는 domain·window·profile 기준으로 묶어 많은 묶음부터 낸다. 개수가 같으면 열쇠 순이다.
func GroupBy(ts []Tab, by string) ([]KeyGroup, error) {
	var keyOf func(Tab) key
	switch by {
	case "domain":
		keyOf = func(t Tab) key {
			h, ok := Host(t.URL)
			return key{null: !ok, s: h}
		}
	case "window":
		keyOf = func(t Tab) key { return key{s: t.Window} }
	case "profile":
		keyOf = func(t Tab) key { return key{s: t.Profile} }
	default:
		return nil, fmt.Errorf("모르는 기준: %s", by)
	}
	out := []KeyGroup{}
	for _, b := range groupBy(ts, keyOf) {
		out = append(out, KeyGroup{Key: b.key.value(), Count: len(b.items), Tabs: b.items})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out, nil
}

// SnapshotTab 은 스냅숏 파일의 탭 하나다. 닫힌 탭은 파일에 적힌 그대로 낸다.
type SnapshotTab struct {
	url key
	raw json.RawMessage
}

func (s *SnapshotTab) UnmarshalJSON(b []byte) error {
	var probe struct {
		URL *string `json:"url"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return err
	}
	s.url = key{null: probe.URL == nil}
	if probe.URL != nil {
		s.url.s = *probe.URL
	}
	s.raw = append(json.RawMessage(nil), b...)
	return nil
}

func (s SnapshotTab) MarshalJSON() ([]byte, error) { return s.raw, nil }

type Snapshot struct {
	TakenAt json.RawMessage `json:"takenAt"`
	Tabs    []SnapshotTab   `json:"tabs"`
}

type DiffResult struct {
	Snapshot string          `json:"snapshot"`
	TakenAt  json.RawMessage `json:"takenAt"`
	Opened   []Tab           `json:"opened"`
	Closed   []SnapshotTab   `json:"closed"`
}

// Diff 는 주소별 개수로 열림·닫힘을 가린다. Dia 를 다시 켠 뒤에도 탭 id 가 같은지 알 수 없기 때문이다.
func Diff(path string, snap Snapshot, now []Tab) DiffResult {
	before := groupBy(snap.Tabs, func(t SnapshotTab) key { return t.url })
	after := groupBy(now, func(t Tab) key { return key{s: t.URL} })
	beforeN := map[key]int{}
	for _, b := range before {
		beforeN[b.key] = len(b.items)
	}
	afterN := map[key]int{}
	for _, b := range after {
		afterN[b.key] = len(b.items)
	}
	r := DiffResult{Snapshot: path, TakenAt: snap.TakenAt, Opened: []Tab{}, Closed: []SnapshotTab{}}
	if r.TakenAt == nil {
		r.TakenAt = json.RawMessage("null")
	}
	for _, b := range after {
		if n := beforeN[b.key]; n < len(b.items) {
			r.Opened = append(r.Opened, b.items[n:]...)
		}
	}
	for _, b := range before {
		if n := afterN[b.key]; n < len(b.items) {
			r.Closed = append(r.Closed, b.items[n:]...)
		}
	}
	return r
}

var markdownEscape = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`)

// Export 는 창·프로필별 Markdown 목록을 만든다. at 은 머리에 적을 시각이다.
func Export(ts []Tab, at string) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# Dia 탭 (%s, %d개)\n", at, len(ts))
	groups := groupBy(ts, func(t Tab) key { return key{s: fmt.Sprintf("%020d\x00%s", t.WindowIndex, t.Profile)} })
	for _, g := range groups {
		first := g.items[0]
		fmt.Fprintf(&b, "\n## 창 %d · %s (%d개)\n\n", first.WindowIndex, first.Profile, len(g.items))
		for _, t := range g.items {
			label := t.Title
			if label == "" {
				label = t.URL
			}
			fmt.Fprintf(&b, "- [%s](<%s>)\n", markdownEscape.Replace(label), t.URL)
		}
	}
	return b.String()
}
