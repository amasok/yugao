// Written from asagao's internal/config/agent_other.go.

//go:build !unix

package config

import "io/fs"

// writableByOthers: the owner and the mode are not looked at on these systems.
func writableByOthers(fs.FileInfo) bool { return false }
