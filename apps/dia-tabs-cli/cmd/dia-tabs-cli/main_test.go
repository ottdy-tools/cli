package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ottdy-tools/cli/apps/dia-tabs-cli/internal/bridge"
)

// fakeOpen 은 macOS open 대신 불려 인자를 기록하고, 앱 대신 정해 둔 응답과 종료 상태를 남긴다.
const fakeOpen = `#!/bin/sh
{ printf '%s|' "$@"; printf '\n'; } >>"$FAKE_LOG"
status_file= out= err=
while [ $# -gt 0 ]; do
  case $1 in
    --env) status_file=${2#DIA_TABS_CLI_STATUS_FILE=}; shift 2 ;;
    --stdout) out=$2; shift 2 ;;
    --stderr) err=$2; shift 2 ;;
    --args) shift; break ;;
    *) shift ;;
  esac
done
[ -n "$out" ] || exit "${FAKE_OPEN_STATUS:-0}"
case $1 in
  dump) cat "$FAKE_DUMP" >"$out" ;;
  open) printf '{"id":"new-tab"}\n' >"$out" ;;
  move) printf '{"moved":"%s","id":"moved-tab","profile":"%s"}\n' "$2" "$3" >"$out" ;;
  *) printf '{}\n' >"$out" ;;
esac
code=${FAKE_STATUS:-0}
: >"$err"
[ "$code" = 0 ] || printf 'fake bridge %s\n' "$code" >"$err"
[ "$code" = none ] || printf '%s\n' "$code" >"$status_file"
`

const dump = `{"windows": [
  {"id": "W1", "name": "one", "activeProfile": "Work", "minimized": false, "visible": true, "zoomed": false,
   "tabs": [
     {"id": "t1", "title": "Alpha [docs]", "url": "https://a.example.com/x", "loading": false, "pinned": true, "focused": true},
     {"id": "t2", "title": "Beta <&>", "url": "https://b.example.org/", "loading": false, "pinned": false, "focused": false},
     {"id": "t3", "title": "Alpha copy", "url": "https://a.example.com/x", "loading": true, "pinned": false, "focused": false}],
   "profiles": [
     {"name": "Work", "tabs": [
       {"id": "t1", "title": "Alpha [docs]", "url": "https://a.example.com/x", "loading": false, "pinned": true, "focused": true},
       {"id": "t2", "title": "Beta <&>", "url": "https://b.example.org/", "loading": false, "pinned": false, "focused": false},
       {"id": "t3", "title": "Alpha copy", "url": "https://a.example.com/x", "loading": true, "pinned": false, "focused": false}]},
     {"name": "Home", "tabs": []}]},
  {"id": "W2", "name": "two", "activeProfile": "Home", "minimized": false, "visible": true, "zoomed": false,
   "tabs": [
     {"id": "t4", "title": "", "url": "https://user@C.Example.net:8443/p", "loading": false, "pinned": false, "focused": true},
     {"id": "t5", "title": "Gamma", "url": "about:blank", "loading": false, "pinned": false, "focused": false}],
   "profiles": [
     {"name": "Work", "tabs": [
       {"id": "t5", "title": "Gamma", "url": "about:blank", "loading": false, "pinned": false, "focused": false},
       {"id": "t6", "title": "Delta", "url": "https://d.example.com/", "loading": false, "pinned": true, "focused": false}]},
     {"name": "Home", "tabs": []}]}]}
`

type harness struct {
	t              *testing.T
	dir, log, home string
	app            string
	open           string
	stdout, stderr bytes.Buffer
	code           int
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	h := &harness{t: t, dir: dir, log: filepath.Join(dir, "open.log"), home: filepath.Join(dir, "home"),
		app: filepath.Join(dir, "libexec", "DiaTabsCLI.app"), open: filepath.Join(dir, "bin", "open")}
	for _, d := range []string{h.app, filepath.Dir(h.open), h.home, filepath.Join(dir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(h.open, []byte(fakeOpen), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dump.json"), []byte(dump), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_LOG", h.log)
	t.Setenv("FAKE_DUMP", filepath.Join(dir, "dump.json"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("TMPDIR", filepath.Join(dir, "tmp"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h.home, ".claude-personal"))
	t.Setenv("FAKE_STATUS", "")
	t.Setenv("FAKE_OPEN_STATUS", "")
	return h
}

func (h *harness) runAs(invoked string, args ...string) {
	h.t.Helper()
	h.stdout.Reset()
	h.stderr.Reset()
	if err := os.WriteFile(h.log, nil, 0o644); err != nil {
		h.t.Fatal(err)
	}
	c := &cli{
		stdout: &h.stdout,
		stderr: &h.stderr,
		bridge: bridge.Bridge{Ctx: context.Background(), App: h.app, Open: h.open, Stderr: &h.stderr},
		now:    func() time.Time { return time.Date(2026, 12, 7, 3, 4, 5, 0, time.FixedZone("KST", 9*3600)) },
		home:   h.home,
	}
	h.code = c.main(invoked, args)
}

func (h *harness) run(args ...string) { h.t.Helper(); h.runAs("dia-tabs-cli", args...) }

func (h *harness) expectCode(want int, what string) {
	h.t.Helper()
	if h.code != want {
		h.t.Fatalf("%s: 종료 코드 %d (기대 %d)\nstdout: %s\nstderr: %s", what, h.code, want, h.stdout.String(), h.stderr.String())
	}
}

func (h *harness) logged(fragment string) bool {
	h.t.Helper()
	b, err := os.ReadFile(h.log)
	if err != nil {
		h.t.Fatal(err)
	}
	return strings.Contains(string(b), fragment)
}

func (h *harness) json(v any) {
	h.t.Helper()
	if err := json.Unmarshal(h.stdout.Bytes(), v); err != nil {
		h.t.Fatalf("JSON 아님: %v\n%s", err, h.stdout.String())
	}
}

func ids(list []map[string]any) []string {
	out := []string{}
	for _, t := range list {
		out = append(out, t["id"].(string))
	}
	return out
}

func TestVersionLine(t *testing.T) {
	h := newHarness(t)
	for _, f := range []string{"-v", "--version"} {
		h.run(f)
		h.expectCode(0, f)
		if got := h.stdout.String(); got != "dia-tabs-cli vdev © 2026 ottdy\n" {
			t.Fatalf("%s: %q", f, got)
		}
		h.runAs("dia-tabs-browser", f)
		if got := h.stdout.String(); got != "dia-tabs-browser vdev © 2026 ottdy\n" {
			t.Fatalf("browser %s: %q", f, got)
		}
	}
}

func TestHelpDoesNotCallApp(t *testing.T) {
	h := newHarness(t)
	for _, a := range [][]string{{"--help"}, {"-h"}, {"help"}, {}, {"list", "--help"}} {
		h.run(a...)
		h.expectCode(0, strings.Join(a, " "))
		if !strings.Contains(h.stdout.String(), "사용법: dia-tabs-cli <명령>") || !strings.Contains(h.stdout.String(), "에이전트가 탭을 정리할 때") {
			t.Fatalf("%v 는 사용법과 에이전트 가이드를 보인다: %s", a, h.stdout.String())
		}
		if h.logged("|") {
			t.Fatalf("%v: 사용법은 앱을 부르지 않는다", a)
		}
	}
}

func TestList(t *testing.T) {
	h := newHarness(t)
	h.run("list")
	h.expectCode(0, "list")
	var got []map[string]any
	h.json(&got)
	if want := []string{"t1", "t2", "t3", "t5", "t6", "t4"}; !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("창마다 프로필 탭 목록을 먼저, 어느 프로필에도 없는 창 탭을 뒤에 낸다: %v", ids(got))
	}
	first := map[string]any{"id": "t1", "window": "W1", "windowIndex": 1.0, "index": 1.0, "title": "Alpha [docs]",
		"url": "https://a.example.com/x", "focused": true, "pinned": true, "loading": false, "profile": "Work"}
	if !reflect.DeepEqual(got[0], first) {
		t.Fatalf("탭 필드: %v", got[0])
	}
	if !strings.HasPrefix(h.stdout.String(), "[\n  {\n    \"id\": \"t1\",\n    \"window\": \"W1\",\n    \"windowIndex\": 1,") {
		t.Fatalf("필드 순서와 들여쓰기: %s", h.stdout.String()[:80])
	}
	if !strings.Contains(h.stdout.String(), `"Beta <&>"`) {
		t.Fatal("HTML 문자를 유니코드 이스케이프로 바꾸지 않는다")
	}
	profiles := map[string]string{}
	where := map[string][2]float64{}
	for _, tab := range got {
		profiles[tab["id"].(string)] = tab["profile"].(string)
		where[tab["id"].(string)] = [2]float64{tab["windowIndex"].(float64), tab["index"].(float64)}
	}
	if want := map[string]string{"t1": "Work", "t2": "Work", "t3": "Work", "t5": "Work", "t6": "Work", "t4": "Home"}; !reflect.DeepEqual(profiles, want) {
		t.Fatalf("profile 은 프로필 탭 목록이 우선이고 없으면 창의 활성 프로필: %v", profiles)
	}
	if where["t5"] != [2]float64{2, 1} || where["t6"] != [2]float64{2, 2} || where["t4"] != [2]float64{2, 1} {
		t.Fatalf("창 번호는 1부터, index 는 가져온 목록 안의 위치: %v", where)
	}
	if !h.logged("|--args|dump|") {
		t.Fatal("list 는 앱에 dump 를 부른다")
	}
}

type group struct {
	URL   string           `json:"url"`
	Key   any              `json:"key"`
	Count int              `json:"count"`
	Tabs  []map[string]any `json:"tabs"`
}

func TestReadCommands(t *testing.T) {
	h := newHarness(t)
	var got []map[string]any
	h.run("find", "ALPHA")
	h.json(&got)
	if !reflect.DeepEqual(ids(got), []string{"t1", "t3"}) {
		t.Fatalf("find 는 제목·주소를 대소문자 무시로 찾는다: %v", ids(got))
	}

	var groups []group
	h.run("dupes")
	h.json(&groups)
	if len(groups) != 1 || groups[0].URL != "https://a.example.com/x" || groups[0].Count != 2 {
		t.Fatalf("dupes 는 주소가 같은 탭만 묶는다: %+v", groups)
	}

	h.run("group", "--by", "domain")
	h.json(&groups)
	keys := []any{}
	for _, g := range groups {
		keys = append(keys, g.Key)
	}
	if want := []any{"a.example.com", nil, "b.example.org", "c.example.net", "d.example.com"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("group --by domain 은 호스트를 소문자로, 호스트 없는 주소는 null, 같은 개수는 열쇠 순: %v", keys)
	}
	h.run("group", "--by", "window")
	h.json(&groups)
	if groups[0].Key != "W1" || groups[0].Count != 3 {
		t.Fatalf("group --by window 는 큰 묶음부터: %+v", groups[0])
	}
	h.run("group", "--by", "profile")
	h.json(&groups)
	if len(groups) != 2 || groups[0].Key != "Work" || groups[0].Count != 5 || groups[1].Key != "Home" || groups[1].Count != 1 {
		t.Fatalf("group --by profile: %+v", groups)
	}
	h.run("group", "--by", "color")
	h.expectCode(2, "group 의 모르는 기준")
	h.run("group")
	h.expectCode(2, "group 은 --by 가 필요하다")
}

func TestSnapshotAndDiff(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.dir, "state", "dia-tabs-cli", "snapshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"20200101T000000Z", "20200102T000000Z"} {
		if err := os.WriteFile(filepath.Join(dir, old+".json"), []byte(`{"takenAt":"old","tabs":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.run("snapshot", "--keep", "2")
	h.expectCode(0, "snapshot")
	snap := strings.TrimSpace(h.stdout.String())
	if snap != filepath.Join(dir, "20261206T180405Z.json") {
		t.Fatalf("snapshot 파일 이름은 UTC 시각: %s", snap)
	}
	var saved struct {
		TakenAt string           `json:"takenAt"`
		Tabs    []map[string]any `json:"tabs"`
	}
	b, err := os.ReadFile(snap)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &saved); err != nil || len(saved.Tabs) != 6 || saved.TakenAt != "2026-12-07T03:04:05+09:00" {
		t.Fatalf("snapshot 은 지금 탭과 시간대가 붙은 시각을 저장한다: %v %s", err, b)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*Z.json"))
	if len(left) != 2 || filepath.Base(left[0]) != "20200102T000000Z.json" {
		t.Fatalf("snapshot --keep 2 는 가장 오래된 것부터 지우고 최근 두 개만 남긴다: %v", left)
	}
	h.run("snapshot", "--keep", "2")
	h.expectCode(1, "같은 초의 snapshot")
	if !strings.Contains(h.stderr.String(), "같은 초에 찍은 스냅숏이 이미 있습니다") {
		t.Fatalf("같은 초의 snapshot 은 덮어쓰지 않는다: %s", h.stderr.String())
	}
	for _, bad := range []string{"0", "-1", "x", "", "+3"} {
		h.run("snapshot", "--keep", bad)
		h.expectCode(2, "snapshot --keep "+bad)
	}

	future := filepath.Join(dir, "29991231T000000Z.json")
	if err := os.WriteFile(future, []byte(`{"takenAt": "2999-12-31T09:00:00+09:00", "tabs": [
  {"id": "old1", "title": "Alpha", "url": "https://a.example.com/x"},
  {"id": "old2", "title": "Gone", "url": "https://gone.example/"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h.run("diff")
	h.expectCode(0, "diff")
	var d struct {
		Snapshot string           `json:"snapshot"`
		TakenAt  string           `json:"takenAt"`
		Opened   []map[string]any `json:"opened"`
		Closed   []map[string]any `json:"closed"`
	}
	h.json(&d)
	if d.Snapshot != future || d.TakenAt != "2999-12-31T09:00:00+09:00" ||
		!reflect.DeepEqual(ids(d.Opened), []string{"t5", "t3", "t2", "t6", "t4"}) ||
		len(d.Closed) != 1 || !reflect.DeepEqual(d.Closed[0], map[string]any{"id": "old2", "title": "Gone", "url": "https://gone.example/"}) {
		t.Fatalf("diff 는 마지막 스냅숏 대비 주소별 개수로 열림·닫힘을 가린다: %+v", d)
	}
	h.run("diff", "")
	h.expectCode(0, "빈 인자 diff 는 마지막 스냅숏과 비교한다")
	h.run("diff", filepath.Join(dir, "nope.json"))
	h.expectCode(5, "없는 스냅숏 파일")
	h.run("diff", dir)
	h.expectCode(5, "디렉터리는 스냅숏 파일이 아니다")
	broken := filepath.Join(h.dir, "broken.json")
	if err := os.WriteFile(broken, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.run("diff", broken)
	h.expectCode(2, "JSON 이 아닌 스냅숏")
	if !strings.Contains(h.stderr.String(), "스냅숏 파일이 JSON 이 아닙니다") {
		t.Fatalf("JSON 이 아닌 스냅숏은 정돈된 안내를 낸다: %s", h.stderr.String())
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	h.run("diff")
	h.expectCode(5, "스냅숏 없는 diff")
}

func TestExport(t *testing.T) {
	h := newHarness(t)
	h.run("export", "--md")
	h.expectCode(0, "export")
	want := "# Dia 탭 (2026-12-07 03:04 KST, 6개)\n" +
		"\n## 창 1 · Work (3개)\n\n" +
		"- [Alpha \\[docs\\]](<https://a.example.com/x>)\n" +
		"- [Beta <&>](<https://b.example.org/>)\n" +
		"- [Alpha copy](<https://a.example.com/x>)\n" +
		"\n## 창 2 · Home (1개)\n\n" +
		"- [https://user@C.Example.net:8443/p](<https://user@C.Example.net:8443/p>)\n" +
		"\n## 창 2 · Work (2개)\n\n" +
		"- [Gamma](<about:blank>)\n" +
		"- [Delta](<https://d.example.com/>)\n"
	if h.stdout.String() != want {
		t.Fatalf("export:\n%s\n기대:\n%s", h.stdout.String(), want)
	}
}

func TestClose(t *testing.T) {
	h := newHarness(t)
	h.run("close", "t2", "t3", "t2")
	h.expectCode(0, "close 미리보기")
	if !strings.Contains(h.stdout.String(), "미리보기: 탭 2개를 닫습니다. 실행하려면 --yes 를 붙입니다.\n") ||
		!strings.Contains(h.stdout.String(), "t2\tWork\t창 1 #2\tBeta <&>\thttps://b.example.org/\n") {
		t.Fatalf("close 미리보기는 개수와 닫을 탭을 보인다: %s", h.stdout.String())
	}
	if h.logged("|--args|close|") {
		t.Fatal("--yes 없는 close 는 닫지 않는다")
	}
	h.run("close", "t2", "t3", "--yes")
	h.expectCode(0, "close --yes")
	if !h.logged("|--args|close|t2|t3|") || !strings.HasSuffix(h.stdout.String(), "닫았습니다.\n") {
		t.Fatalf("close --yes 는 앱에 닫기를 부른다: %s", h.stdout.String())
	}
	h.run("close", "t2", "nope", "--yes")
	h.expectCode(5, "없는 탭 close")
	if h.logged("|--args|close|") {
		t.Fatal("없는 탭이 섞인 close 는 아무것도 닫지 않는다")
	}
	h.run("close", "t2", "--profile", "Work")
	h.expectCode(2, "close 는 --profile 을 받지 않는다")
	h.run("close", "t2", "--bogus")
	h.expectCode(2, "모르는 옵션")
	h.run("close", "t2", "--profile")
	h.expectCode(2, "값 없는 --profile")
	h.run("nope")
	h.expectCode(2, "모르는 명령")
}

func TestOpenMoveFocusSetURLWindow(t *testing.T) {
	h := newHarness(t)
	h.run("open", "javascript:alert(1)", "--yes")
	h.expectCode(2, "javascript 주소 open")
	if h.logged("|") {
		t.Fatal("http(s) 가 아닌 주소는 앱을 부르지 않는다")
	}
	h.run("open", "https://", "--yes")
	h.expectCode(2, "호스트 없는 주소")
	h.run("open", "https://x.example/", "--profile", "Nope", "--yes")
	h.expectCode(5, "없는 프로필 open")
	if !strings.Contains(h.stderr.String(), "있는 프로필: Home, Work") {
		t.Fatalf("없는 프로필 오류는 있는 프로필을 보인다: %s", h.stderr.String())
	}
	h.run("open", "https://x.example/", "--profile", "Home")
	h.expectCode(0, "open 미리보기")
	if h.logged("|--args|open|") {
		t.Fatal("--yes 없는 open 은 열지 않는다")
	}
	h.run("open", "https://x.example/", "--profile", "Home", "--yes")
	if !h.logged("|--args|open|https://x.example/|Home|false|") || h.stdout.String() != "new-tab\n" {
		t.Fatalf("open --yes 는 프로필과 함께 앱을 부르고 새 탭 id 를 낸다: %s", h.stdout.String())
	}
	h.run("open", "https://x.example/", "--yes")
	if !h.logged("|--args|open|https://x.example/||false|") {
		t.Fatal("프로필 없는 open 은 빈 프로필로 앱을 부른다")
	}

	h.run("move", "t1")
	h.expectCode(2, "move 는 --profile 이 필요하다")
	h.run("move", "t1", "--profile", "Home", "--yes")
	if !h.logged("|--args|move|t1|Home|") || h.stdout.String() != "moved-tab\n" {
		t.Fatalf("move --yes 는 Dia 가 준 새 탭 id 를 낸다: %s", h.stdout.String())
	}

	h.run("focus", "t4")
	if h.logged("|--args|focus|") {
		t.Fatal("--yes 없는 focus 는 옮겨 가지 않는다")
	}
	h.run("focus", "t4", "--yes")
	if !h.logged("|--args|focus|t4|") {
		t.Fatal("focus --yes")
	}

	h.run("set-url", "t5", "data:text/html,x", "--yes")
	h.expectCode(2, "data 주소 set-url")
	h.run("set-url", "t5", "https://y.example/", "--yes")
	if !h.logged("|--args|set-url|t5|https://y.example/|") {
		t.Fatal("set-url --yes")
	}

	h.run("window", "W2", "minimized", "maybe", "--yes")
	h.expectCode(2, "창 값 오류")
	h.run("window", "W2", "hidden", "true", "--yes")
	h.expectCode(2, "창 속성 오류")
	h.run("window", "W9", "minimized", "true", "--yes")
	h.expectCode(5, "없는 창")
	h.run("window", "W2", "minimized", "true")
	if h.logged("|--args|window|") || !strings.Contains(h.stdout.String(), "창 2(W2)의 속성을 바꿉니다: minimized=true.") {
		t.Fatalf("--yes 없는 window 는 바꾸지 않는다: %s", h.stdout.String())
	}
	h.run("window", "W2", "minimized", "true", "--yes")
	if !h.logged("|--args|window|W2|minimized|true|") {
		t.Fatal("window --yes")
	}
}

func TestAppExitCodes(t *testing.T) {
	h := newHarness(t)
	for _, c := range []struct {
		status string
		code   int
	}{{"3", 3}, {"4", 4}, {"none", 1}} {
		t.Setenv("FAKE_STATUS", c.status)
		h.run("list")
		h.expectCode(c.code, "앱 종료 상태 "+c.status)
	}
	t.Setenv("FAKE_STATUS", "4")
	h.run("list")
	if !strings.Contains(h.stderr.String(), "fake bridge 4") {
		t.Fatalf("앱의 표준 오류를 그대로 넘긴다: %s", h.stderr.String())
	}
	t.Setenv("FAKE_STATUS", "")
	if err := os.RemoveAll(h.app); err != nil {
		t.Fatal(err)
	}
	h.run("list")
	h.expectCode(1, "앱이 없음")
	if !strings.Contains(h.stderr.String(), "DiaTabsCLI.app 이 없습니다") {
		t.Fatalf("앱이 없으면 경로를 알린다: %s", h.stderr.String())
	}
}

func TestInterruptedWithoutMessage(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &cli{stdout: &h.stdout, stderr: &h.stderr, home: h.home, now: time.Now,
		bridge: bridge.Bridge{Ctx: ctx, App: h.app, Open: h.open, Stderr: &h.stderr}}
	for _, args := range [][]string{{"list"}, {"browse", "mailto:x@example.com"}} {
		if code := c.main("dia-tabs-cli", args); code != 130 || h.stderr.Len() != 0 {
			t.Fatalf("%v: 멈춘 실행은 130 으로 끝나고 내부 오류를 쓰지 않는다: %d %q", args, code, h.stderr.String())
		}
	}
}

func TestBrowse(t *testing.T) {
	h := newHarness(t)
	cfg := filepath.Join(h.dir, "config", "dia-tabs-cli", "accounts.json")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(`{"accounts": {"~/.claude": "", "~/.claude-personal/": "Personal"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	noTemp := func(what string) {
		t.Helper()
		left, _ := os.ReadDir(filepath.Join(h.dir, "tmp"))
		if len(left) != 0 {
			t.Fatalf("%s: 임시 폴더를 남긴다", what)
		}
	}

	h.runAs("dia-tabs-browser", "https://z.example/a")
	h.expectCode(0, "browse")
	if !h.logged("|--args|open|https://z.example/a|Personal|true|") || h.logged("-b|company.thebrowser.dia|") {
		t.Fatal("browse 는 계정에 대응한 프로필로 열고 기본 동작을 더하지 않는다")
	}
	noTemp("browse")

	t.Setenv("FAKE_STATUS", "4")
	h.runAs("dia-tabs-browser", "https://z.example/b")
	t.Setenv("FAKE_STATUS", "")
	h.expectCode(0, "앱이 실패한 browse")
	if !h.logged("-b|company.thebrowser.dia|https://z.example/b|") {
		t.Fatal("앱이 실패하면 Dia 기본 동작으로 연다")
	}
	noTemp("앱이 실패한 browse")

	t.Setenv("CLAUDE_CONFIG_DIR", "")
	h.runAs("dia-tabs-browser", "https://z.example/c")
	if h.logged("|--args|") || !h.logged("-b|company.thebrowser.dia|https://z.example/c|") {
		t.Fatal("대응이 비어 있으면 앱을 부르지 않고 Dia 기본 동작으로 연다")
	}

	h.runAs("dia-tabs-browser", "mailto:someone@example.com")
	if !h.logged("mailto:someone@example.com|") || h.logged("company.thebrowser.dia") {
		t.Fatal("http(s) 아닌 주소는 시스템 기본 동작으로 연다")
	}

	t.Setenv("FAKE_OPEN_STATUS", "7")
	h.runAs("dia-tabs-browser", "mailto:someone@example.com")
	t.Setenv("FAKE_OPEN_STATUS", "")
	h.expectCode(7, "open 의 종료 코드를 그대로 낸다")

	if err := os.WriteFile(cfg, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h.home, ".claude-personal"))
	h.runAs("dia-tabs-browser", "https://z.example/d")
	h.expectCode(0, "설정을 못 읽은 browse")
	if !h.logged("-b|company.thebrowser.dia|https://z.example/d|") || !strings.Contains(h.stderr.String(), "읽지 못해 Dia 기본 동작으로 엽니다") {
		t.Fatalf("설정을 못 읽어도 링크를 연다: %s", h.stderr.String())
	}

	h.runAs("dia-tabs-browser")
	h.expectCode(2, "주소 없는 browse")
}

func TestComplete(t *testing.T) {
	h := newHarness(t)
	h.run("__complete", "profiles")
	if h.stdout.String() != "Home\t프로필\nWork\t프로필\n" {
		t.Fatalf("profiles: %q", h.stdout.String())
	}
	h.run("__complete", "windows")
	if h.stdout.String() != "W1\t창 1 one\nW2\t창 2 two\n" {
		t.Fatalf("windows: %q", h.stdout.String())
	}
	h.run("__complete", "tabs")
	if !strings.HasPrefix(h.stdout.String(), "t1\tAlpha [docs]\n") || !strings.Contains(h.stdout.String(), "t4\thttps://user@C.Example.net:8443/p\n") {
		t.Fatalf("tabs: %q", h.stdout.String())
	}
	t.Setenv("FAKE_STATUS", "3")
	h.run("__complete", "tabs")
	if h.code == 0 || h.stderr.Len() != 0 {
		t.Fatalf("Dia 가 꺼져 있으면 아무것도 쓰지 않고 실패한다: %d %q", h.code, h.stderr.String())
	}
}
