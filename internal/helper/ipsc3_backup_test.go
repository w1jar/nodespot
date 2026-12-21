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

// A backup without passwords of a config that still has the token in Extra
// network options leaves it out (second review of try/ipsc3, at 14744fb).
func TestBackupIPSC3LegacyToken(t *testing.T) {
	const conf = `{"version":2,"connections":[{"id":"dmr","name":"VKDMR"}],"station":{"callsign":"N0CALL"},"modes":{"dmr":{"values":{"dmr_id":"1234567","address":"ipsc3.vkdmr.com:55555","options":"options=ForceDMO=1;DashboardToken=example-token"}}}}`
	c, err := parseNodeConfig([]byte(conf))
	if err != nil {
		t.Fatal(err)
	}
	stripSecrets(c)
	b, err := encodeNodeConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "example-token") {
		t.Error("inline dashboard token in backup with secrets excluded")
	}
	if !strings.Contains(string(b), "ForceDMO=1") {
		t.Error("the other options were dropped")
	}
}
