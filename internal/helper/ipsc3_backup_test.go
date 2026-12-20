package helper

import (
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

// A backup made without passwords has no IPSC3 dashboard token.
func TestBackupIPSC3DashboardToken(t *testing.T) {
	c := &node.Config{Modes: map[string]mode.Settings{"dmr:vk": {Values: map[string]string{"address": "ipsc3.vkdmr.com:55555", "options": "options=ForceDMO=1", "dashboard_token": "example-token"}}}}
	if !hasSecrets(c) {
		t.Error("the dashboard token is not a secret of the backup")
	}
	stripSecrets(c)
	b, _ := encodeNodeConfig(c)
	if strings.Contains(string(b), "example-token") {
		t.Errorf("dashboard token in backup after stripSecrets, hasSecrets=%v", hasSecrets(c))
	}
}
