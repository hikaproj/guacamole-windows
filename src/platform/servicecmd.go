package platform

import "strings"

// ServiceBinPath is the command line the Service Control Manager stores for the
// GuacWin service: the launcher in its hidden service-run mode, with the
// installation folder passed explicitly.
//
// The quoting matters and used to be the reason the installer could not register
// the service: "sc.exe create" receives the whole line as one argument and then
// splits it again, so a path under "C:\Program Files\GuacWin" lost its quotes
// and the SCM tried to start "C:\Program.exe". Building the line here, with a
// tested rule, keeps the installer, the settings app and `guacwin service
// install` from each inventing their own quoting.
func ServiceBinPath(exePath, root string) string {
	parts := []string{quoteWindowsArgument(exePath), "service-run"}
	if root = strings.TrimSpace(root); root != "" {
		parts = append(parts, "--root", quoteWindowsArgument(root))
	}
	return strings.Join(parts, " ")
}

// quoteWindowsArgument quotes one argument the way CreateProcess and the C
// runtime expect (CommandLineToArgvW rules): surround with double quotes,
// backslash-escape embedded quotes, and double the backslashes that would
// otherwise escape the closing quote.
func quoteWindowsArgument(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\"") && !strings.HasSuffix(arg, `\`) {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, r := range arg {
		switch r {
		case '\\':
			backslashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, backslashes*2+1))
			b.WriteRune(r)
			backslashes = 0
		default:
			b.WriteString(strings.Repeat(`\`, backslashes))
			backslashes = 0
			b.WriteRune(r)
		}
	}
	b.WriteString(strings.Repeat(`\`, backslashes*2))
	b.WriteByte('"')
	return b.String()
}
