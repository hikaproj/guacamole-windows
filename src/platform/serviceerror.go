package platform

import (
	"errors"
	"fmt"
	"strings"
)

// ServiceFailure is why a Windows service operation did not work. The settings
// app, the installer and `guacwin service` all print one of these instead of the
// raw sc.exe output, because "the service did something wrong" and "you are not
// an administrator" used to look the same: every failure was reported as missing
// administrator rights, which sent people looking for a permission problem that
// did not exist.
type ServiceFailure int

const (
	// ServiceFailureNone means no failure.
	ServiceFailureNone ServiceFailure = iota
	// ServiceFailureElevation is a real permission problem (ERROR_ACCESS_DENIED).
	ServiceFailureElevation
	// ServiceFailureNotRegistered means there is no service with that name
	// (ERROR_SERVICE_DOES_NOT_EXIST, 1060).
	ServiceFailureNotRegistered
	// ServiceFailureAlreadyRunning means a start was requested for a service
	// that already runs (ERROR_SERVICE_ALREADY_RUNNING, 1056).
	ServiceFailureAlreadyRunning
	// ServiceFailureNotRunning means a stop was requested for a service that is
	// already stopped (ERROR_SERVICE_NOT_ACTIVE, 1062).
	ServiceFailureNotRunning
	// ServiceFailureLocked means the Service Control Manager still holds the
	// name (ERROR_SERVICE_MARKED_FOR_DELETE 1072, ERROR_SERVICE_EXISTS 1073) or
	// the service is in the middle of starting or stopping.
	ServiceFailureLocked
	// ServiceFailureDisabled means the service start type is disabled (1058).
	ServiceFailureDisabled
	// ServiceFailureTimeout means the helper command did not answer in time.
	ServiceFailureTimeout
	// ServiceFailureUnknown is anything else; the raw output is kept.
	ServiceFailureUnknown
)

// Label is the sentence shown to the user for this kind of failure.
func (f ServiceFailure) Label() string {
	switch f {
	case ServiceFailureNone:
		return ""
	case ServiceFailureElevation:
		return "管理者権限がありません (Windows のアクセス拒否)。管理者として実行し直してください。"
	case ServiceFailureNotRegistered:
		return "サービス GuacWin は登録されていません。"
	case ServiceFailureAlreadyRunning:
		return "サービス GuacWin は既に実行中です。"
	case ServiceFailureNotRunning:
		return "サービス GuacWin は既に停止しています。"
	case ServiceFailureLocked:
		return "サービス GuacWin は Windows 側で処理中です (削除待ち・起動中・停止中)。少し待ってからもう一度お試しください。"
	case ServiceFailureDisabled:
		return "サービス GuacWin は「無効」に設定されています。開始方法を「自動」に変えてください。"
	case ServiceFailureTimeout:
		return "Windows のサービス応答が時間内に返りませんでした。時間をおいて再度お試しください。"
	default:
		return "Windows サービスを操作できませんでした。"
	}
}

// NeedsElevation reports whether retrying as an administrator could help. Only a
// real access denial does; a timeout, a busy service or an unregistered service
// would fail the same way in an elevated process.
func (f ServiceFailure) NeedsElevation() bool { return f == ServiceFailureElevation }

// win32Codes are the sc.exe / Windows error numbers GuacWin understands.
var win32Codes = []struct {
	code   string
	failed ServiceFailure
}{
	{"1072", ServiceFailureLocked},        // ERROR_SERVICE_MARKED_FOR_DELETE
	{"1073", ServiceFailureLocked},        // ERROR_SERVICE_EXISTS
	{"1060", ServiceFailureNotRegistered}, // ERROR_SERVICE_DOES_NOT_EXIST
	{"1056", ServiceFailureAlreadyRunning},
	{"1062", ServiceFailureNotRunning},
	{"1058", ServiceFailureDisabled},
	{"5", ServiceFailureElevation}, // ERROR_ACCESS_DENIED
}

// ClassifyServiceFailure turns the output of sc.exe (or a Go error) into one of
// the kinds above.
//
// The output is searched for the numeric code Windows prints ("FAILED 1060:" or
// "(5)"), never for a message, because sc.exe is translated into every Windows
// language and a Japanese "アクセスが拒否されました" cannot be matched reliably in
// an English, German or Chinese installation.
func ClassifyServiceFailure(out string, err error) ServiceFailure {
	if err == nil {
		return ServiceFailureNone
	}
	if errors.Is(err, ErrCommandTimeout) {
		return ServiceFailureTimeout
	}
	text := strings.ToUpper(out)
	for _, known := range win32Codes {
		if scFailedCode(text, known.code) {
			return known.failed
		}
	}
	// exec.ExitError's text is "exit status 1060" for an sc.exe that failed.
	msg := strings.ToUpper(err.Error())
	for _, known := range win32Codes {
		if scFailedCode(msg, known.code) || scExitStatusCode(msg, known.code) {
			return known.failed
		}
	}
	return ServiceFailureUnknown
}

// scFailedCode looks for the two forms sc.exe prints a failure in: a number
// directly after FAILED ("[SC] OpenService FAILED 1060:"), or a number inside
// parentheses as part of a Win32 message ("... (5)").
func scFailedCode(text, code string) bool {
	for _, marker := range []string{"FAILED ", "("} {
		if numberAfter(text, marker, code) {
			return true
		}
	}
	return false
}

// scExitStatusCode matches the "exit status NNNN" text of an ExitError.
func scExitStatusCode(text, code string) bool {
	return numberAfter(text, "EXIT STATUS ", code)
}

// numberAfter reports whether text contains marker immediately followed by code,
// where code is not part of a longer number or a longer word.
func numberAfter(text, marker, code string) bool {
	for i := 0; ; {
		j := strings.Index(text[i:], marker)
		if j < 0 {
			return false
		}
		at := i + j + len(marker)
		if strings.HasPrefix(text[at:], code) {
			end := at + len(code)
			if end >= len(text) || !isDigit(text[end]) {
				return true
			}
		}
		i = at
	}
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// ServiceError wraps a failed service operation with its kind and the raw output,
// so a caller can decide whether to offer "run as administrator" and still log
// what Windows actually said.
type ServiceError struct {
	Fail ServiceFailure
	Out  string
	Err  error
}

func (e *ServiceError) Error() string {
	msg := e.Fail.Label()
	if e.Err != nil {
		return fmt.Sprintf("%s (%v)", msg, e.Err)
	}
	return msg
}

func (e *ServiceError) Unwrap() error { return e.Err }

// NewServiceError classifies out/err and returns nil when err is nil.
func NewServiceError(out string, err error) error {
	if err == nil {
		return nil
	}
	return &ServiceError{Fail: ClassifyServiceFailure(out, err), Out: out, Err: err}
}
