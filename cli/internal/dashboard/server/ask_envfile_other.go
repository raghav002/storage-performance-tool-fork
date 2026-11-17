//go:build !unix

package server

import (
	"errors"
	"os"
)

func askEnvFileOwner(os.FileInfo) error {
	return errors.New("SPITFIRE_ASK_ENV_FILE is only loaded on Unix, where mode 0600 can be checked. It was not loaded.")
}
