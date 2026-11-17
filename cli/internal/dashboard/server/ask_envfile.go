package server

import (
	"errors"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// readAskEnvFile loads SPITFIRE_ASK_* values from a private file.
// A missing file is not an error. A symlink or a file other users can read
// is refused and its contents are not parsed. The error text never includes
// file contents.
func readAskEnvFile(path string) (map[string]string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, errors.New("SPITFIRE_ASK_ENV_FILE could not be read. It was not loaded.")
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("SPITFIRE_ASK_ENV_FILE must be a regular file, not a symlink. It was not loaded.")
	}
	if err := askEnvFileOwner(info); err != nil {
		return nil, err
	}
	parsed, err := godotenv.Read(path)
	if err != nil {
		return nil, errors.New("SPITFIRE_ASK_ENV_FILE could not be parsed. It was not loaded.")
	}
	out := make(map[string]string, len(parsed))
	for key, value := range parsed {
		if strings.HasPrefix(key, "SPITFIRE_ASK_") {
			out[key] = strings.TrimSpace(value)
		}
	}
	return out, nil
}
