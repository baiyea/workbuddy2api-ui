package pool

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
)

// One metadata file per domestic account, beside the pool state. No UID in paths.
func (p *Pool) CNCatalogPath(uid string) string {
	if p.stateFp == "" || uid == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p.stateFp), "cn-models", fmt.Sprintf("%x.json", sha256.Sum256([]byte(uid))))
}
