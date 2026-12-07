// Package bridge 는 Dia 에 Apple Event 를 보내는 DiaTabsCLI.app 을 띄우고 결과를 받는다.
// macOS 자동화 권한은 Apple Event 를 보낸 앱 단위로 묻고 기억하므로, 터미널이 아니라 이 앱에만 Dia 제어 권한을 준다.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	ExitFailure       = 1
	ExitUsage         = 2
	ExitDiaNotRunning = 3
	ExitNoPermission  = 4
	ExitNotFound      = 5
	ExitInterrupted   = 130
)

// ExitError 는 정해진 종료 코드로 끝내야 하는 실패다. Message 가 비면 앱이 이미 표준 오류에 사유를 썼다.
type ExitError struct {
	Code    int
	Message string
}

func (e *ExitError) Error() string { return e.Message }

type Bridge struct {
	Ctx    context.Context
	App    string
	Open   string
	Stderr io.Writer
}

// DefaultApp 은 실행 파일 옆 ../libexec/DiaTabsCLI.app 이다. Homebrew 는 bin 과 opt 를 심볼릭 링크로 두므로 링크를 푼 실제 위치에서 찾는다.
func DefaultApp() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(exe)), "libexec", "DiaTabsCLI.app"), nil
}

// Call 은 앱을 open -W 로 띄운다. open -W 는 앱의 종료 코드를 돌려주지 않으므로 앱이 DIA_TABS_CLI_STATUS_FILE 에 남긴 값을 쓴다.
// 앱의 표준 출력을 돌려주고, 표준 오류는 그대로 b.Stderr 로 넘긴다.
func (b Bridge) Call(args ...string) ([]byte, error) {
	if info, err := os.Stat(b.App); err != nil || !info.IsDir() {
		return nil, &ExitError{ExitFailure, fmt.Sprintf("DiaTabsCLI.app 이 없습니다: %s", b.App)}
	}
	work, err := os.MkdirTemp("", "dia-tabs-cli.")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	status, stdout, stderr := filepath.Join(work, "status"), filepath.Join(work, "out"), filepath.Join(work, "err")

	cmd := exec.CommandContext(b.Ctx, b.Open, append([]string{"-W", "-n", "-g", "-j",
		"--env", "DIA_TABS_CLI_STATUS_FILE=" + status, "--stdout", stdout, "--stderr", stderr, b.App, "--args"}, args...)...)
	cmd.Stderr = b.Stderr
	if err := cmd.Run(); err != nil {
		if b.Ctx.Err() != nil {
			return nil, &ExitError{Code: ExitInterrupted}
		}
		return nil, &ExitError{ExitFailure, "DiaTabsCLI.app 을 띄우지 못했습니다."}
	}

	out, err := os.ReadFile(stdout)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if msg, err := os.ReadFile(stderr); err == nil {
		_, _ = b.Stderr.Write(msg)
	}
	code, err := os.ReadFile(status)
	if err != nil {
		return nil, &ExitError{ExitFailure, "DiaTabsCLI.app 이 종료 상태를 남기지 않고 끝났습니다."}
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(code)))
	switch {
	case err != nil:
		return nil, &ExitError{ExitFailure, fmt.Sprintf("DiaTabsCLI.app 이 알 수 없는 종료 상태를 남겼습니다: %q", strings.TrimSpace(string(code)))}
	case n != 0:
		return out, &ExitError{Code: n}
	}
	return out, nil
}
