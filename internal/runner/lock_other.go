//go:build !unix

package runner

import "os"

func lock(*os.File) bool { return true }

func share(*os.File) bool { return true }
