// Package companion describes the sole operation exposed by the volunteer renderer.
// Requests contain no shell commands, input paths, network destinations or scripts.
package companion

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const Width, Height = 160, 90
const PixelBytes = Width * Height * 3

func ID(publicPEM string) string {
	hash := sha256.Sum256([]byte(publicPEM))
	return "vol-" + hex.EncodeToString(hash[:16])
}

type Update struct {
	Device    string `json:"device"`
	Sequence  int64  `json:"sequence"`
	Stop      bool   `json:"stop"`
	Preset    string `json:"preset"`
	Pixels    []byte `json:"pixels"`
	Signature string `json:"signature"`
}

func (u Update) Proof() []byte {
	u.Signature = ""
	data, _ := json.Marshal(u)
	return append([]byte("friday-render-v1\n"), data...)
}
func Allowed(p string) bool { return p == "nebula" || p == "sunset" }
