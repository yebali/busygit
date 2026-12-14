package ime

import "testing"

// TestRestoreIsIdempotent 에서는 입력기 API가 없거나 실패해도 멈추지 않으며 Restore를 여러 번 호출할 수 있다.
//
//nolint:paralleltest // 프로세스가 공유하는 입력기 상태를 저장하고 복원한다.
func TestRestoreIsIdempotent(t *testing.T) {
	Restore() // Save 호출 전
	Save()
	Save() // 두 번째 호출은 무시한다.
	Restore()
	Restore()
}
