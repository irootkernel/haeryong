package main

import (
	"haeryong.local/haeryong/internal/application/service"
)

func profileArgs(s service.Selection) []string {
	return []string{"--profile", s.Profile, "--data-dir", s.DataDir, "--json"}
}
