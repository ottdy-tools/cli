// Command dia-tabs-cli 는 Dia 브라우저의 열린 탭을 읽고 정리한다. Dia 에 보내는 Apple Event 는 DiaTabsCLI.app 이 보낸다.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ottdy-tools/cli/apps/dia-tabs-cli/internal/bridge"
	"github.com/ottdy-tools/cli/apps/dia-tabs-cli/internal/runtimechannel"
	"github.com/ottdy-tools/cli/apps/dia-tabs-cli/internal/store"
	"github.com/ottdy-tools/cli/apps/dia-tabs-cli/internal/tabs"
)

var version = "dev"
var runtimeStatePath string

const (
	name        = "dia-tabs-cli"
	browserName = "dia-tabs-browser"
	diaBundleID = "company.thebrowser.dia"
	keepDefault = 100
)

func versionLine(name, version string) string {
	return fmt.Sprintf("%s v%s © 2026 ottdy\n", name, version)
}

const usage = `사용법: dia-tabs-cli <명령> [인자]

읽기(결과는 JSON, export 는 Markdown)
  list                               모든 탭
  find <검색어>                      제목·주소에 검색어가 든 탭(영문 대소문자 무시)
  dupes                              주소가 같은 탭 묶음
  group --by domain|window|profile   도메인·창·프로필별 묶음
  snapshot [--keep N]                지금 탭을 저장하고 최근 N개(기본 100)만 남김
  diff [<스냅숏 파일>]               마지막 스냅숏 대비 열린·닫힌 탭(주소 기준)
  export [--md]                      창·프로필별 Markdown 목록

조작(--yes 가 없으면 대상만 보이고 바꾸지 않음)
  close <탭 id>... [--yes]
  open <http(s) 주소> [--profile <이름>] [--yes]
  move <탭 id> --profile <이름> [--yes]
  focus <탭 id> [--yes]
  set-url <탭 id> <http(s) 주소> [--yes]
  window <창 id> minimized|zoomed|visible true|false [--yes]

링크 열기
  browse <주소>                      Claude 계정에 맞는 Dia 프로필로 바로 엶(dia-tabs-browser 가 부름)

  -h, --help                         사용법
  -v, --version                      버전

종료 코드: 0 성공, 1 실패, 2 사용법·입력 오류, 3 Dia 꺼짐, 4 자동화 권한 없음, 5 대상(탭·창·프로필·스냅숏) 없음

에이전트가 탭을 정리할 때
  1) dupes, group --by domain 으로 정리 후보를 고르고, 지난 정리 뒤 바뀐 탭은 diff 로 봅니다.
  2) 바꾸는 명령은 --yes 없이 먼저 실행해 미리보기를 사용자에게 그대로 보이고 승인을 받습니다.
  3) 승인받은 명령에 --yes 를 붙여 실행하고 list 로 결과를 확인합니다.
  4) 정리를 마치면 snapshot 으로 다음 비교의 기준을 남깁니다.
  - 탭 제목과 주소는 사용자의 개인 정보입니다. PR·티켓·메시지·외부 문서에 옮기지 않고, 필요하면 개수만 씁니다.
  - move 와 open --profile 뒤에는 Dia 가 탭에 새 id 를 주므로, 이어지는 명령에는 출력된 새 id 를 씁니다.
  - 종료 코드 3 이면 Dia 를 켜지 않고 사용자에게 알립니다. 4 면 시스템 설정 > 개인정보 보호 및 보안 > 자동화 > DiaTabsCLI 에서 Dia 를 켜도록 안내합니다.
`

// allowed 는 명령마다 받는 옵션이다.
var allowed = map[string][]string{
	"list": nil, "find": nil, "dupes": nil, "diff": nil, "browse": nil,
	"group":    {"by"},
	"snapshot": {"keep"},
	"export":   {"md"},
	"close":    {"yes"}, "focus": {"yes"}, "set-url": {"yes"}, "window": {"yes"},
	"open": {"yes", "profile"}, "move": {"yes", "profile"},
	"__complete": nil,
}

func main() {
	target, err := runtimechannel.ReleaseExecutable(version, runtimeStatePath, name)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, name+":", err)
		os.Exit(1)
	}
	if target != "" {
		if err := syscall.Exec(target, os.Args, os.Environ()); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, name+": release 실행 실패:", err)
			os.Exit(1)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	app, err := bridge.DefaultApp()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, name+":", err)
		os.Exit(1)
	}
	c := &cli{
		stdout: os.Stdout,
		stderr: os.Stderr,
		bridge: bridge.Bridge{Ctx: ctx, App: app, Open: "open", Stderr: os.Stderr},
		now:    time.Now,
		home:   os.Getenv("HOME"),
	}
	code := c.main(filepath.Base(os.Args[0]), os.Args[1:])
	if ctx.Err() != nil {
		code = bridge.ExitInterrupted
	}
	stop()
	os.Exit(code)
}

type cli struct {
	stdout, stderr io.Writer
	bridge         bridge.Bridge
	now            func() time.Time
	home           string

	yes               bool
	profile, by, keep string
	seen              []string
}

func fail(code int, format string, args ...any) error {
	return &bridge.ExitError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// main 은 종료 코드를 낸다. dia-tabs-browser 로 불리면 browse 로 간다.
func (c *cli) main(invoked string, args []string) int {
	if invoked == browserName {
		if len(args) == 1 && (args[0] == "-v" || args[0] == "--version") {
			fmt.Fprint(c.stdout, versionLine(browserName, version))
			return 0
		}
		args = append([]string{"browse"}, args...)
	}
	err := c.run(args)
	var exit *bridge.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		if exit.Message != "" {
			fmt.Fprintf(c.stderr, "%s: %s\n", name, exit.Message)
		}
		return exit.Code
	default:
		fmt.Fprintf(c.stderr, "%s: %v\n", name, err)
		return bridge.ExitFailure
	}
}

func (c *cli) run(args []string) error {
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	if cmd == "-v" || cmd == "--version" {
		fmt.Fprint(c.stdout, versionLine(name, version))
		return nil
	}
	c.keep = strconv.Itoa(keepDefault)
	var pos []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--yes":
			c.yes = true
			c.seen = append(c.seen, "yes")
		case "--md":
			c.seen = append(c.seen, "md")
		case "--profile", "--by", "--keep":
			if i+1 == len(args) {
				return fail(bridge.ExitUsage, "%s 에 값이 필요합니다.", a)
			}
			i++
			switch a {
			case "--profile":
				c.profile = args[i]
			case "--by":
				c.by = args[i]
			case "--keep":
				c.keep = args[i]
			}
			c.seen = append(c.seen, a[2:])
		case "-h", "--help":
			fmt.Fprint(c.stdout, usage)
			return nil
		default:
			if strings.HasPrefix(a, "--") {
				return fail(bridge.ExitUsage, "모르는 옵션: %s", a)
			}
			pos = append(pos, a)
		}
	}

	switch cmd {
	case "", "-h", "--help", "help":
		fmt.Fprint(c.stdout, usage)
		return nil
	}
	ok, known := allowed[cmd]
	if !known {
		return fail(bridge.ExitUsage, "모르는 명령: %s (dia-tabs-cli --help)", cmd)
	}
	for _, s := range c.seen {
		if !contains(ok, s) {
			return fail(bridge.ExitUsage, "%s 은 --%s 을 받지 않습니다.", cmd, s)
		}
	}

	switch cmd {
	case "list":
		return c.list(pos)
	case "find":
		return c.find(pos)
	case "dupes":
		return c.dupes(pos)
	case "group":
		return c.group(pos)
	case "snapshot":
		return c.snapshot(pos)
	case "diff":
		return c.diff(pos)
	case "export":
		return c.export(pos)
	case "close":
		return c.close(pos)
	case "open":
		return c.open(pos)
	case "move":
		return c.move(pos)
	case "focus":
		return c.focus(pos)
	case "set-url":
		return c.setURL(pos)
	case "window":
		return c.window(pos)
	case "browse":
		return c.browse(pos)
	default:
		return c.complete(pos)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (c *cli) load() (tabs.Dump, []tabs.Tab, error) {
	out, err := c.bridge.Call("dump")
	if err != nil {
		return tabs.Dump{}, nil, err
	}
	var d tabs.Dump
	if err := json.Unmarshal(out, &d); err != nil {
		return tabs.Dump{}, nil, fmt.Errorf("DiaTabsCLI.app 의 dump 를 읽지 못했습니다: %w", err)
	}
	return d, tabs.Flatten(d), nil
}

func (c *cli) emit(v any) error {
	enc := json.NewEncoder(c.stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// preview 는 --yes 가 없을 때 할 일을 보이고 true 를 낸다. 호출한 명령은 바꾸지 않고 끝난다.
func (c *cli) preview(what, detail string) bool {
	if c.yes {
		return false
	}
	fmt.Fprintf(c.stdout, "미리보기: %s 실행하려면 --yes 를 붙입니다.\n", what)
	if detail != "" {
		fmt.Fprintln(c.stdout, detail)
	}
	return true
}

func requireTab(ts []tabs.Tab, id string) (tabs.Tab, error) {
	for _, t := range ts {
		if t.ID == id {
			return t, nil
		}
	}
	return tabs.Tab{}, fail(bridge.ExitNotFound, "없는 탭 id: %s", id)
}

func requireProfile(d tabs.Dump, profile string) error {
	if tabs.HasProfile(d, profile) {
		return nil
	}
	return fail(bridge.ExitNotFound, "없는 프로필: %s (있는 프로필: %s)", profile, strings.Join(tabs.ProfileNames(d), ", "))
}

func isWebURL(u string) bool {
	return (strings.HasPrefix(u, "http://") && len(u) > len("http://")) ||
		(strings.HasPrefix(u, "https://") && len(u) > len("https://"))
}

func checkURL(u string) error {
	if isWebURL(u) {
		return nil
	}
	return fail(bridge.ExitUsage, "http·https 주소만 받습니다: %s", u)
}

func (c *cli) list(pos []string) error {
	if len(pos) != 0 {
		return fail(bridge.ExitUsage, "사용법: list")
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	return c.emit(ts)
}

func (c *cli) find(pos []string) error {
	if len(pos) != 1 {
		return fail(bridge.ExitUsage, "사용법: find <검색어>")
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	return c.emit(tabs.Find(ts, pos[0]))
}

func (c *cli) dupes(pos []string) error {
	if len(pos) != 0 {
		return fail(bridge.ExitUsage, "사용법: dupes")
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	return c.emit(tabs.Dupes(ts))
}

func (c *cli) group(pos []string) error {
	if len(pos) != 0 || !contains([]string{"domain", "window", "profile"}, c.by) {
		return fail(bridge.ExitUsage, "사용법: group --by domain|window|profile")
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	groups, err := tabs.GroupBy(ts, c.by)
	if err != nil {
		return err
	}
	return c.emit(groups)
}

func (c *cli) snapshot(pos []string) error {
	if len(pos) != 0 {
		return fail(bridge.ExitUsage, "사용법: snapshot [--keep N]")
	}
	keep, err := strconv.Atoi(c.keep)
	if err != nil || keep < 1 || strings.TrimLeft(c.keep, "0123456789") != "" {
		return fail(bridge.ExitUsage, "--keep 은 1 이상의 정수입니다: %s", c.keep)
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	path, err := store.Save(store.SnapshotDir(c.home), ts, c.now(), keep)
	if errors.Is(err, store.ErrSnapshotExists) {
		return fail(bridge.ExitFailure, "같은 초에 찍은 스냅숏이 이미 있습니다: %s", path)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, path)
	return nil
}

func (c *cli) diff(pos []string) error {
	if len(pos) > 1 {
		return fail(bridge.ExitUsage, "사용법: diff [<스냅숏 파일>]")
	}
	var path string
	if len(pos) == 1 && pos[0] != "" {
		path = pos[0]
	} else {
		files, err := store.Snapshots(store.SnapshotDir(c.home))
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return fail(bridge.ExitNotFound, "스냅숏이 없습니다. 먼저 snapshot 을 실행합니다.")
		}
		path = files[len(files)-1]
	}
	if info, err := os.Stat(path); errors.Is(err, os.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return fail(bridge.ExitNotFound, "스냅숏 파일이 없습니다: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var snap tabs.Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fail(bridge.ExitUsage, "스냅숏 파일이 JSON 이 아닙니다: %s", path)
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	return c.emit(tabs.Diff(path, snap, ts))
}

func (c *cli) export(pos []string) error {
	if len(pos) != 0 {
		return fail(bridge.ExitUsage, "사용법: export [--md]")
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	fmt.Fprint(c.stdout, tabs.Export(ts, c.now().Format("2006-01-02 15:04 MST")))
	return nil
}

func (c *cli) close(pos []string) error {
	if len(pos) == 0 {
		return fail(bridge.ExitUsage, "사용법: close <탭 id>... [--yes]")
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	var rows []string
	for _, id := range pos {
		t, err := requireTab(ts, id)
		if err != nil {
			return err
		}
		if row := tabs.Row(t); !contains(rows, row) {
			rows = append(rows, row)
		}
	}
	what := fmt.Sprintf("탭 %d개를 닫습니다.", len(rows))
	if c.preview(what, strings.Join(rows, "\n")) {
		return nil
	}
	fmt.Fprintf(c.stdout, "%s\n%s\n", what, strings.Join(rows, "\n"))
	if _, err := c.bridge.Call(append([]string{"close"}, pos...)...); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "닫았습니다.")
	return nil
}

func newTabID(out []byte) (string, error) {
	var r struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &r); err != nil || r.ID == "" {
		return "", fmt.Errorf("DiaTabsCLI.app 이 새 탭 id 를 내지 않았습니다")
	}
	return r.ID, nil
}

func (c *cli) open(pos []string) error {
	if len(pos) != 1 {
		return fail(bridge.ExitUsage, "사용법: open <http(s) 주소> [--profile <이름>] [--yes]")
	}
	if err := checkURL(pos[0]); err != nil {
		return err
	}
	d, _, err := c.load()
	if err != nil {
		return err
	}
	where := "맨 앞 창"
	if c.profile != "" {
		if err := requireProfile(d, c.profile); err != nil {
			return err
		}
		where = "프로필 " + c.profile
	}
	if c.preview(fmt.Sprintf("새 탭을 엽니다(%s). 주소: %s", where, pos[0]), "") {
		return nil
	}
	out, err := c.bridge.Call("open", pos[0], c.profile, "false")
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stderr, "새 탭을 열었습니다(%s).\n", where)
	id, err := newTabID(out)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, id)
	return nil
}

func (c *cli) move(pos []string) error {
	if len(pos) != 1 || c.profile == "" {
		return fail(bridge.ExitUsage, "사용법: move <탭 id> --profile <이름> [--yes]")
	}
	d, ts, err := c.load()
	if err != nil {
		return err
	}
	t, err := requireTab(ts, pos[0])
	if err != nil {
		return err
	}
	if err := requireProfile(d, c.profile); err != nil {
		return err
	}
	if c.preview(fmt.Sprintf("탭을 다른 프로필로 옮깁니다(대상 프로필: %s). 옮긴 탭은 Dia 가 새 id 를 줍니다.", c.profile), tabs.Row(t)) {
		return nil
	}
	out, err := c.bridge.Call("move", pos[0], c.profile)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stderr, "탭을 옮겼습니다(대상 프로필: %s). 새 탭 id 를 냅니다.\n", c.profile)
	id, err := newTabID(out)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, id)
	return nil
}

func (c *cli) focus(pos []string) error {
	if len(pos) != 1 {
		return fail(bridge.ExitUsage, "사용법: focus <탭 id> [--yes]")
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	t, err := requireTab(ts, pos[0])
	if err != nil {
		return err
	}
	if c.preview("이 탭으로 옮겨 가고 그 창을 앞으로 가져옵니다.", tabs.Row(t)) {
		return nil
	}
	if _, err := c.bridge.Call("focus", pos[0]); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "옮겨 갔습니다: %s\n", pos[0])
	return nil
}

func (c *cli) setURL(pos []string) error {
	if len(pos) != 2 {
		return fail(bridge.ExitUsage, "사용법: set-url <탭 id> <http(s) 주소> [--yes]")
	}
	if err := checkURL(pos[1]); err != nil {
		return err
	}
	_, ts, err := c.load()
	if err != nil {
		return err
	}
	t, err := requireTab(ts, pos[0])
	if err != nil {
		return err
	}
	if c.preview("탭 주소를 바꿉니다. 새 주소: "+pos[1], tabs.Row(t)) {
		return nil
	}
	if _, err := c.bridge.Call("set-url", pos[0], pos[1]); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "바꿨습니다: %s → %s\n", pos[0], pos[1])
	return nil
}

func (c *cli) window(pos []string) error {
	if len(pos) != 3 {
		return fail(bridge.ExitUsage, "사용법: window <창 id> minimized|zoomed|visible true|false [--yes]")
	}
	if !contains([]string{"minimized", "zoomed", "visible"}, pos[1]) {
		return fail(bridge.ExitUsage, "창 속성은 minimized·zoomed·visible 입니다: %s", pos[1])
	}
	if pos[2] != "true" && pos[2] != "false" {
		return fail(bridge.ExitUsage, "값은 true·false 입니다: %s", pos[2])
	}
	d, _, err := c.load()
	if err != nil {
		return err
	}
	index := tabs.WindowIndex(d, pos[0])
	if index == 0 {
		return fail(bridge.ExitNotFound, "없는 창 id: %s", pos[0])
	}
	if c.preview(fmt.Sprintf("창 %d(%s)의 속성을 바꿉니다: %s=%s.", index, pos[0], pos[1], pos[2]), "") {
		return nil
	}
	if _, err := c.bridge.Call(append([]string{"window"}, pos...)...); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "바꿨습니다: 창 %s %s=%s\n", pos[0], pos[1], pos[2])
	return nil
}

// browse 는 사용자가 누른 링크라 어떤 실패에도 삼키지 않는다. 대응한 프로필로 못 열면 Dia 기본 동작으로 연다.
func (c *cli) browse(pos []string) error {
	if len(pos) != 1 {
		return fail(bridge.ExitUsage, "사용법: browse <주소>")
	}
	link := pos[0]
	if !isWebURL(link) {
		return c.system(link)
	}
	claudeDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if claudeDir == "" {
		claudeDir = filepath.Join(c.home, ".claude")
	}
	file := store.AccountsFile(c.home)
	profile, err := store.AccountProfile(file, claudeDir, c.home)
	if err != nil {
		fmt.Fprintf(c.stderr, "%s: %s 를 읽지 못해 Dia 기본 동작으로 엽니다.\n", name, file)
		profile = ""
	}
	if profile != "" {
		_, err := c.bridge.Call("open", link, profile, "true")
		if err == nil {
			return nil
		}
		var exit *bridge.ExitError
		if errors.As(err, &exit) && exit.Message != "" {
			fmt.Fprintf(c.stderr, "%s: %s\n", name, exit.Message)
		}
	}
	return c.system("-b", diaBundleID, link)
}

// system 은 macOS open 으로 넘기고 그 종료 코드로 끝난다.
func (c *cli) system(args ...string) error {
	cmd := exec.CommandContext(c.bridge.Ctx, c.bridge.Open, args...)
	cmd.Stdout, cmd.Stderr = c.stdout, c.stderr
	err := cmd.Run()
	if err != nil && c.bridge.Ctx.Err() != nil {
		return &bridge.ExitError{Code: bridge.ExitInterrupted}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return &bridge.ExitError{Code: exit.ExitCode()}
	}
	return err
}

// complete 는 셸 자동완성이 부르는 숨은 명령이다. 한 줄에 「값<탭>설명」을 낸다.
func (c *cli) complete(pos []string) error {
	if len(pos) != 1 {
		return fail(bridge.ExitUsage, "사용법: __complete tabs|profiles|windows")
	}
	c.bridge.Stderr = io.Discard
	d, ts, err := c.load()
	if err != nil {
		return &bridge.ExitError{Code: bridge.ExitFailure}
	}
	switch pos[0] {
	case "tabs":
		for _, t := range ts {
			label := t.Title
			if label == "" {
				label = t.URL
			}
			fmt.Fprintf(c.stdout, "%s\t%s\n", t.ID, oneLine(label))
		}
	case "profiles":
		for _, p := range tabs.ProfileNames(d) {
			fmt.Fprintf(c.stdout, "%s\t%s\n", p, "프로필")
		}
	case "windows":
		for i, w := range d.Windows {
			fmt.Fprintf(c.stdout, "%s\t창 %d %s\n", w.ID, i+1, oneLine(w.Name))
		}
	default:
		return fail(bridge.ExitUsage, "사용법: __complete tabs|profiles|windows")
	}
	return nil
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
