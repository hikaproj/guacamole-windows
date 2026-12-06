//go:build !windows

package gui

import (
	"fmt"
	"os"
)

// Run reports that the settings window exists only on Windows. Development
// builds keep the package compilable and testable.
func Run(args []string) int {
	if _, err := ParseArgs(args); err == ErrHelp {
		fmt.Print(Usage)
		return 0
	} else if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	fmt.Fprintln(os.Stderr, "GuacWin 自動起動・サービス設定は Windows でのみ利用できます。")
	return 1
}
