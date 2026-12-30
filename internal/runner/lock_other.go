//go:build !unix

package runner

import "os"

func lock(*os.File, bool) bool { return true }
