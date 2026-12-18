package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"workbuddy2api/internal/auth"
	"workbuddy2api/internal/upstream"
)

// Store only model metadata. Neither the grant nor its digest goes to disk.
type cnCatalogFile struct {
	Scope  string               `json:"scope"`
	Models []upstream.ModelInfo `json:"models"`
}

func catalogScope(a *auth.Auth) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("cn\x00"+a.UID+"\x00"+a.Domain+"\x00"+a.EnterpriseID)))
}

const catalogBytes = 4 << 20

func readCNCatalog(path, scope string) []upstream.ModelInfo {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, catalogBytes+1))
	var v cnCatalogFile
	if err != nil || len(data) > catalogBytes || json.Unmarshal(data, &v) != nil || v.Scope != scope || len(v.Models) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	for _, m := range v.Models {
		if strings.TrimSpace(m.ID) == "" || seen[m.ID] || strings.ContainsAny(m.ID, "\r\n\x00") || m.ContextWindow < 0 || m.MaxTokens < 0 {
			return nil
		}
		seen[m.ID] = true
	}
	return v.Models
}

func saveCNCatalog(path, scope string, models []upstream.ModelInfo) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(cnCatalogFile{Scope: scope, Models: models})
	if err != nil {
		return err
	}
	if len(data) > catalogBytes {
		return fmt.Errorf("catalog too large")
	}
	f, err := os.CreateTemp(dir, ".models-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
