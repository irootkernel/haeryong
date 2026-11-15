package main

import (
	"encoding/json"
	"path/filepath"
)

func authoringSelectors(opt options, checkout string) (json.RawMessage, error) {
	flags := map[string]string{}
	for k, v := range opt.flags {
		if k == "credential" || k == "client-dir" || k == "operation-id" {
			continue
		}
		if k == "input" || k == "request-file" {
			absolute, e := filepath.Abs(v)
			if e != nil {
				return nil, e
			}
			v = absolute
		}
		flags[k] = v
	}
	return json.Marshal(struct {
		Command  []string
		Flags    map[string]string
		Checkout string
	}{opt.command, flags, checkout})
}
