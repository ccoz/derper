package derper

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// 顶层配置
type Config struct {
	ACLs    []ACL   `json:"acls"`
	SSH     []SSH   `json:"ssh"`
	DerpMap DerpMap `json:"derpMap"`
}

// ACL 规则
type ACL struct {
	Action string   `json:"action"`
	Src    []string `json:"src"`
	Dst    []string `json:"dst"`
}

// SSH 规则
type SSH struct {
	Action string   `json:"action"`
	Src    []string `json:"src"`
	Dst    []string `json:"dst"`
	Users  []string `json:"users"`
}

// DERP 映射
type DerpMap struct {
	OmitDefaultRegions bool                 `json:"OmitDefaultRegions"`
	Regions            map[int]*DERPRegionR `json:"Regions"`
}

func generateACLConfig(regions map[int]*DERPRegionR) Config {
	cfg := Config{
		ACLs: []ACL{
			{
				Action: "accept",
				Src:    []string{"*"},
				Dst:    []string{"*:*"},
			},
		},
		SSH: []SSH{
			{
				Action: "check",
				Src:    []string{"autogroup:member"},
				Dst:    []string{"autogroup:self"},
				Users:  []string{"autogroup:nonroot", "root"},
			},
		},
		DerpMap: DerpMap{
			OmitDefaultRegions: true,
			Regions:            regions,
		},
	}
	return cfg
}

func UpdateACL(regions map[int]*DERPRegionR, account string, apiKey string) (string, error) {
	account = strings.TrimSpace(account)
	apiKey = strings.TrimSpace(apiKey)
	if account == "" || apiKey == "" {
		return "", fmt.Errorf("tailscale account or api key is empty")
	}

	url := "https://api.tailscale.com/api/v2/tailnet/" + account + "/acl"
	cfg := generateACLConfig(regions)

	// Encode the full ACL document that will be sent to Tailscale.
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal ACL config: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(out))
	if err != nil {
		return "", fmt.Errorf("create ACL request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("send ACL request: %w", err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read ACL response: %w", err)
	}

	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = res.Status
		}
		return string(body), fmt.Errorf("tailscale API returned %s: %s", res.Status, msg)
	}

	return string(body), nil
}
