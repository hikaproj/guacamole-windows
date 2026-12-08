package platform

import "fmt"

// ElevationEvidence is what Windows reported about the token of the current
// process. It exists so the decision "is this process running as an
// administrator" can be made (and tested) without Windows: the Windows side only
// collects the facts, this side judges them.
//
// Two separate questions are involved and conflating them is what produced the
// sporadic "administrator rights are missing" message:
//
//   - Is the token elevated (TokenElevation)? A process started through UAC, or
//     one whose manifest asks for administrator rights, has an elevated token.
//   - Does the token belong to the Administrators group? True for every
//     administrator account, but on a UAC machine the token of a normally
//     started process carries that group as "deny only", so it is not enough on
//     its own.
//
// A process is an administrator when either answer is yes: the elevated token is
// the normal case, and the group membership covers machines where UAC is off or
// the account is the built-in Administrator.
type ElevationEvidence struct {
	// Elevated is TokenElevation.TokenIsElevated.
	Elevated bool
	// ElevatedKnown is false when GetTokenInformation could not be read.
	ElevatedKnown bool
	// InAdministrators is CheckTokenMembership(BUILTIN\Administrators).
	InAdministrators bool
	// MembershipKnown is false when CheckTokenMembership could not be called.
	MembershipKnown bool
	// TokenError and MembershipError keep the reason a check failed, so a log
	// can say "the token could not be read" instead of "no rights".
	TokenError      error
	MembershipError error
}

// IsAdministrator answers the question the settings app and the installer ask.
func (e ElevationEvidence) IsAdministrator() bool {
	if e.ElevatedKnown && e.Elevated {
		return true
	}
	if e.MembershipKnown && e.InAdministrators {
		return true
	}
	return false
}

// Explain describes the evidence in one line for the log. It is written so a
// person reading the log can tell a real permission problem from a failed check.
func (e ElevationEvidence) Explain() string {
	describe := func(known bool, value bool, err error, yes, no, unknown string) string {
		switch {
		case !known && err != nil:
			return fmt.Sprintf("%s (%v)", unknown, err)
		case !known:
			return unknown
		case value:
			return yes
		default:
			return no
		}
	}
	return "管理者権限: " + describe(e.ElevatedKnown, e.Elevated, e.TokenError,
		"あり (昇格済みトークン)", "なし (昇格していません)", "トークンを読めませんでした") +
		" / Administrators グループ: " + describe(e.MembershipKnown, e.InAdministrators, e.MembershipError,
		"含む", "含まない", "確認できませんでした")
}
