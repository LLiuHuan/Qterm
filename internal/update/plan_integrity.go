package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

type updatePlanBinding struct {
	Archive       string   `json:"archive"`
	ArchiveSHA256 string   `json:"archiveSha256"`
	Target        string   `json:"target"`
	Pid           int      `json:"pid"`
	Nonce         string   `json:"nonce"`
	Args          []string `json:"args"`
}

func UpdatePlanDigest(plan UpdatePlan) string {
	args := plan.Args
	if args == nil {
		args = []string{}
	}
	binding := updatePlanBinding{
		Archive:       plan.Archive,
		ArchiveSHA256: plan.ArchiveSHA256,
		Target:        plan.Target,
		Pid:           plan.Pid,
		Nonce:         plan.Nonce,
		Args:          args,
	}
	body, _ := json.Marshal(binding)
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}
