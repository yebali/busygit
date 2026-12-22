package git

import (
	"cmp"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// noTerminal 은 Git과 SSH가 콘솔을 차지하지 않고 종료하거나 실패하도록 한다.
func noTerminal(cmd *exec.Cmd, ssh bool) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(cmd.Env, "GCM_INTERACTIVE=false")
	if ssh {
		// Windows OpenSSH는 숨은 콘솔에서 암호나 호스트 키 확인의 답을 끝없이 기다린다. askpass를 강제하고 없으면 실패하게 한다.
		// HTTPS에서는 Git도 SSH_ASKPASS를 실행해 오류 문구가 늘어나므로 ssh일 수 있을 때만 넣는다.
		cmd.Env = append(cmd.Env, "SSH_ASKPASS_REQUIRE=force", "SSH_ASKPASS="+cmp.Or(os.Getenv("SSH_ASKPASS"), "busygit-no-prompt"))
	}
}
