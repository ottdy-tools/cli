// Package store 는 스냅숏 파일과 Claude 계정별 Dia 프로필 대응표를 다룬다.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ottdy-tools/cli/apps/dia-tabs-cli/internal/tabs"
)

// ErrSnapshotExists 는 같은 초에 찍은 스냅숏이 이미 있다는 뜻이다.
var ErrSnapshotExists = errors.New("snapshot exists")

func xdg(name, home, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return filepath.Join(home, fallback)
}

func SnapshotDir(home string) string {
	return filepath.Join(xdg("XDG_STATE_HOME", home, ".local/state"), "dia-tabs-cli", "snapshots")
}

func AccountsFile(home string) string {
	return filepath.Join(xdg("XDG_CONFIG_HOME", home, ".config"), "dia-tabs-cli", "accounts.json")
}

// Snapshots 는 스냅숏 파일을 오래된 것부터 낸다. 파일 이름이 UTC 시각이라 이름 순이 시간 순이다.
func Snapshots(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*Z.json"))
	if err != nil {
		return nil, err
	}
	out := files[:0]
	for _, f := range files {
		if info, err := os.Stat(f); err == nil && info.Mode().IsRegular() {
			out = append(out, f)
		}
	}
	return out, nil
}

// Save 는 지금 탭을 스냅숏으로 저장하고 최근 keep 개만 남긴다.
func Save(dir string, ts []tabs.Tab, now time.Time, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, now.UTC().Format("20060102T150405Z")+".json")
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(struct {
		TakenAt string     `json:"takenAt"`
		Tabs    []tabs.Tab `json:"tabs"`
	}{now.Format(time.RFC3339), ts}); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return path, ErrSnapshotExists
		}
		return path, err
	}
	if _, err := f.Write(body.Bytes()); err != nil {
		f.Close()
		return path, err
	}
	if err := f.Close(); err != nil {
		return path, err
	}
	files, err := Snapshots(dir)
	if err != nil {
		return path, err
	}
	for _, old := range files[:max(len(files)-keep, 0)] {
		if err := os.Remove(old); err != nil {
			return path, err
		}
	}
	return path, nil
}

// AccountProfile 은 대응표에서 Claude 설정 디렉터리(claudeDir)에 맞는 Dia 프로필 이름을 찾는다.
// 대응표가 없거나 맞는 항목이 없으면 빈 문자열이다. 키의 ~ 와 끝의 / 는 무시하고, 같은 디렉터리가 여러 번 있으면 파일의 앞 항목을 쓴다.
func AccountProfile(file, claudeDir, home string) (string, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var root struct {
		Accounts json.RawMessage `json:"accounts"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		return "", err
	}
	if len(root.Accounts) == 0 || string(root.Accounts) == "null" {
		return "", nil
	}
	dec := json.NewDecoder(bytes.NewReader(root.Accounts))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return "", fmt.Errorf("accounts 는 객체여야 합니다")
	}
	want := normalize(claudeDir, home)
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return "", err
		}
		var v string
		if err := dec.Decode(&v); err != nil {
			return "", err
		}
		if normalize(k.(string), home) == want {
			return v, nil
		}
	}
	return "", nil
}

func normalize(dir, home string) string {
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		dir = home + dir[1:]
	}
	return strings.TrimRight(dir, "/")
}
