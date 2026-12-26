package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

const minSecret = 16

// Values from this repository. Anyone can sign an admin session with them.
var publishedSecrets = map[string]bool{
	"change-me-please-use-a-long-random-secret": true,
	"change-this-to-a-long-random-string":       true,
}

// SessionSecret returns a key that is safe to sign sessions with. A weak or
// published value is replaced with a random key stored in dataDir, so sessions
// survive a restart. The bool says that replacement happened.
func SessionSecret(configured, dataDir string) (string, bool, error) {
	if len(configured) >= minSecret && !publishedSecrets[configured] {
		return configured, false, nil
	}
	path := filepath.Join(dataDir, "session.key")
	if b, err := os.ReadFile(path); err == nil {
		if key := strings.TrimSpace(string(b)); len(key) >= minSecret {
			return key, true, nil
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", false, err
	}
	key := hex.EncodeToString(raw)
	return key, true, os.WriteFile(path, []byte(key+"\n"), 0o600)
}
