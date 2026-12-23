//go:build unix && !linux && !darwin

package gitx

import "os"

func isTerminal(*os.File) bool { return false }
