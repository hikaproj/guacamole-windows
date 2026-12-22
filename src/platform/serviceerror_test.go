package platform

import (
	"errors"
	"strings"
	"testing"
)

// TestIsAdministratorFollowsEitherFact covers the decision itself. The sporadic
// "administrator rights are missing" report came from a token that was elevated
// while the group check said no (and the other way round on machines where UAC
// is off), so each combination is pinned here.
func TestIsAdministratorFollowsEitherFact(t *testing.T) {
	cases := []struct {
		name string
		ev   ElevationEvidence
		want bool
	}{
		{"elevated token", ElevationEvidence{ElevatedKnown: true, Elevated: true}, true},
		{"elevated token only", ElevationEvidence{ElevatedKnown: true, Elevated: true, MembershipKnown: true}, true},
		{"in administrators, not elevated", ElevationEvidence{ElevatedKnown: true, MembershipKnown: true, InAdministrators: true}, true},
		{"normal user", ElevationEvidence{ElevatedKnown: true, MembershipKnown: true}, false},
		{"token unreadable, membership says no", ElevationEvidence{MembershipKnown: true, TokenError: errors.New("denied")}, false},
		{"token unreadable, membership says yes", ElevationEvidence{MembershipKnown: true, InAdministrators: true, TokenError: errors.New("denied")}, true},
		{"everything unreadable", ElevationEvidence{
			TokenError: errors.New("open"), MembershipError: errors.New("sid"),
		}, false},
	}
	for _, c := range cases {
		if got := c.ev.IsAdministrator(); got != c.want {
			t.Errorf("%s: IsAdministrator() = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestElevationExplainSeparatesFailureFromDenial keeps the log honest: a check
// that could not run must not read like a permission decision.
func TestElevationExplainSeparatesFailureFromDenial(t *testing.T) {
	failed := ElevationEvidence{TokenError: errors.New("OpenProcessToken failed")}
	if !strings.Contains(failed.Explain(), "読めませんでした") {
		t.Errorf("a failed token read should say so: %s", failed.Explain())
	}
	denied := ElevationEvidence{ElevatedKnown: true, MembershipKnown: true}
	if !strings.Contains(denied.Explain(), "昇格していません") || strings.Contains(denied.Explain(), "読めませんでした") {
		t.Errorf("a real denial should read as a denial: %s", denied.Explain())
	}
	granted := ElevationEvidence{ElevatedKnown: true, Elevated: true, MembershipKnown: true, InAdministrators: true}
	if !strings.Contains(granted.Explain(), "あり") {
		t.Errorf("an elevated process should read as elevated: %s", granted.Explain())
	}
}

func TestClassifyServiceFailure(t *testing.T) {
	cases := []struct {
		name string
		out  string
		err  error
		want ServiceFailure
	}{
		{"no error", "", nil, ServiceFailureNone},
		{"english access denied", "[SC] OpenSCManager FAILED 5:\r\n\r\nAccess is denied.\r\n", errors.New("exit status 5"), ServiceFailureElevation},
		{"japanese access denied", "[SC] OpenSCManager FAILED 5:\r\n\r\nアクセスが拒否されました。\r\n", errors.New("exit status 5"), ServiceFailureElevation},
		{"win32 message parenthesis", "[SC] CreateService FAILED 1073:\r\n\r\nThe specified service already exists.", errors.New("exit status 1073"), ServiceFailureLocked},
		{"marked for delete", "[SC] DeleteService FAILED 1072:\r\n\r\nThe specified service has been marked for deletion.", errors.New("exit status 1072"), ServiceFailureLocked},
		{"not registered", "[SC] OpenService FAILED 1060:\r\n\r\nThe specified service does not exist as an installed service.", errors.New("exit status 1060"), ServiceFailureNotRegistered},
		{"already running", "[SC] StartService FAILED 1056:\r\n\r\nAn instance of the service is already running.", errors.New("exit status 1056"), ServiceFailureAlreadyRunning},
		{"not running", "[SC] ControlService FAILED 1062:\r\n\r\nThe service has not been started.", errors.New("exit status 1062"), ServiceFailureNotRunning},
		{"disabled", "[SC] StartService FAILED 1058:\r\n\r\nThe service cannot be started.", errors.New("exit status 1058"), ServiceFailureDisabled},
		{"timeout", "", ErrCommandTimeout, ServiceFailureTimeout},
		{"wrapped timeout", "", errors.Join(errors.New("sc.exe"), ErrCommandTimeout), ServiceFailureTimeout},
		{"exit status only", "", errors.New("exit status 5"), ServiceFailureElevation},
		{"unknown", "[SC] Something else failed.", errors.New("exit status 1"), ServiceFailureUnknown},
		// A display name that happens to contain a number must not be read as a
		// Windows error code.
		{"number inside a name", "[SC] QueryServiceConfig SUCCESS 1072 times", errors.New("exit status 1"), ServiceFailureUnknown},
	}
	for _, c := range cases {
		if got := ClassifyServiceFailure(c.out, c.err); got != c.want {
			t.Errorf("%s: ClassifyServiceFailure = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestServiceFailureLabelsAndElevation(t *testing.T) {
	if ServiceFailureElevation.Label() == "" || !ServiceFailureElevation.NeedsElevation() {
		t.Error("access denied should ask for an administrator")
	}
	for _, f := range []ServiceFailure{
		ServiceFailureNotRegistered, ServiceFailureAlreadyRunning, ServiceFailureNotRunning,
		ServiceFailureLocked, ServiceFailureDisabled, ServiceFailureTimeout, ServiceFailureUnknown,
	} {
		if f.Label() == "" {
			t.Errorf("%v has no label", f)
		}
		if f.NeedsElevation() {
			t.Errorf("%v must not ask for an administrator", f)
		}
	}
}

func TestNewServiceErrorKeepsOutput(t *testing.T) {
	if err := NewServiceError("out", nil); err != nil {
		t.Fatalf("nil error should stay nil: %v", err)
	}
	err := NewServiceError("[SC] StartService FAILED 1056:", errors.New("exit status 1056"))
	if err == nil {
		t.Fatal("expected an error")
	}
	var se *ServiceError
	if !errors.As(err, &se) {
		t.Fatalf("wrong type: %T", err)
	}
	if se.Fail != ServiceFailureAlreadyRunning {
		t.Errorf("Fail = %v", se.Fail)
	}
	if !strings.Contains(se.Out, "1056") {
		t.Errorf("raw output lost: %q", se.Out)
	}
}
