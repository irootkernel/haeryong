package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

func DraftPreviewChannel(d Draft) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("draft-preview:%s:%d:%s:%s:%s", d.ID, d.Revision, d.ContentSetID, d.PayloadSHA, d.MetadataHash)))
	raw := sum[:16]
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return hex.EncodeToString(raw[:4]) + "-" + hex.EncodeToString(raw[4:6]) + "-" + hex.EncodeToString(raw[6:8]) + "-" + hex.EncodeToString(raw[8:10]) + "-" + hex.EncodeToString(raw[10:])
}
