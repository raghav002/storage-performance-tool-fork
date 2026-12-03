//go:build unix

package server

import (
	"errors"
	"os"
	"syscall"
)

func askEnvFileOwner(info os.FileInfo) error {
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("SPITFIRE_ASK_ENV_FILE must be owner-only (mode 0600). It was not loaded.")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("SPITFIRE_ASK_ENV_FILE ownership could not be checked. It was not loaded.")
	}
	if int64(stat.Uid) != int64(os.Getuid()) {
		return errors.New("SPITFIRE_ASK_ENV_FILE must be owned by the dashboard user. It was not loaded.")
	}
	return nil
}
