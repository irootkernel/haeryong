package configuration

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// exposureSnapshot preserves the local endpoint fields expected by Gul's
// safeConfigurationImpact URL allowlist (exposure/{before,after}/{configured_local_endpoint,local_forwarding_endpoint})
// after EPIC-015 retired Haeryong-hosted remote management exposure.
type exposureSnapshot struct {
	ConfiguredLocalEndpoint string `json:"configured_local_endpoint"`
	LocalForwardingEndpoint string `json:"local_forwarding_endpoint"`
}

type exposureImpact struct {
	Changed                           bool             `json:"changed"`
	Before                            exposureSnapshot `json:"before"`
	After                             exposureSnapshot `json:"after"`
	ProxyConfigurationChangedByCommit bool             `json:"proxy_configuration_changed_by_commit"`
	PrivateProxyAction                string           `json:"private_proxy_action"`
}

func (s *Service) exposureSnapshot(value map[string]any) exposureSnapshot {
	network := value["network"].(map[string]any)
	listener := network["listener"].(map[string]any)
	endpoint := "http://" + listener["bind"].(string) + ":" + fmt.Sprint(listener["port"])
	forwarding := endpoint
	if s.ListenerOverride && s.RuntimeEndpoint != "" {
		forwarding = s.RuntimeEndpoint
	}
	return exposureSnapshot{
		ConfiguredLocalEndpoint: endpoint,
		LocalForwardingEndpoint: forwarding,
	}
}

func (s *Service) exposureImpact(old, next map[string]any) exposureImpact {
	before, after := s.exposureSnapshot(old), s.exposureSnapshot(next)
	changed := !reflect.DeepEqual(before, after)
	action := "none"
	if changed {
		action = "reauthenticate_local_cli_on_new_port"
	}
	return exposureImpact{Changed: changed, Before: before, After: after, PrivateProxyAction: action}
}

func hasExposurePreview(impact json.RawMessage) bool {
	var value struct {
		Exposure *exposureImpact `json:"exposure"`
	}
	return json.Unmarshal(impact, &value) == nil && value.Exposure != nil
}
