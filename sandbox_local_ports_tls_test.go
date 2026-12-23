package claude

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSandboxNetworkConfig_AllowLocalPortsAndTLSOptionsJSON(t *testing.T) {
	yes := true
	net := SandboxNetworkConfig{
		AllowLocalPorts: []int{3000, 5432},
		TLSTerminate: &SandboxTLSTerminateConfig{
			ExcludeDomains:   &[]string{"pinned.example.com"},
			OnlyWhereNeeded:  &yes,
			ExtraCACertPaths: &[]string{"/etc/corp-ca.pem"},
		},
	}
	data, err := json.Marshal(net)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"allowLocalPorts":[3000,5432],"tlsTerminate":{"excludeDomains":["pinned.example.com"],"onlyWhereNeeded":true,"extraCaCertPaths":["/etc/corp-ca.pem"]}}`
	if string(data) != want {
		t.Errorf("got %s\nwant %s", data, want)
	}
	var back SandboxNetworkConfig
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, net) {
		t.Errorf("round trip: got %#v, want %#v", back, net)
	}
}

// tlsTerminate is still replaced whole, so the new keys from the settings
// are not paired with the option's certificate.
func TestMergeSandboxSettings_TLSTerminateNewKeysReplacedWhole(t *testing.T) {
	base := map[string]any{"network": map[string]any{
		"tlsTerminate":    map[string]any{"excludeDomains": []any{"a.example"}, "onlyWhereNeeded": true},
		"allowLocalPorts": []any{float64(8080)},
	}}
	got, err := mergeSandboxSettings(base, &SandboxSettings{Network: &SandboxNetworkConfig{
		TLSTerminate:    &SandboxTLSTerminateConfig{CACertPath: "/ca.pem", CAKeyPath: "/ca.key"},
		AllowLocalPorts: []int{9090},
	}}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"network": map[string]any{
		"tlsTerminate":    map[string]any{"caCertPath": "/ca.pem", "caKeyPath": "/ca.key"},
		"allowLocalPorts": []any{float64(9090)},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}
}

// SandboxTLSTerminateConfig was comparable before it gained list fields;
// keep it so, since callers may compare values or use them as map keys.
func TestSandboxTLSTerminateConfig_Comparable(t *testing.T) {
	if !reflect.TypeOf(SandboxTLSTerminateConfig{}).Comparable() {
		t.Fatal("SandboxTLSTerminateConfig is not comparable")
	}
	a := SandboxTLSTerminateConfig{CACertPath: "/ca.pem"}
	if a != (SandboxTLSTerminateConfig{CACertPath: "/ca.pem"}) {
		t.Error("equal values compare unequal")
	}
}
