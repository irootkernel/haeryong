package main

import "net/url"

func maintenanceReadCLIInput(opt options) (string, error) {
	a := opt.command
	if len(a) != 3 || a[0] != "scan" || (a[1] != "report" && a[1] != "members" && a[1] != "items") || !operationID.MatchString(a[2]) {
		return "", invalid("use scan report|members|items JOB [--cursor CURSOR] [--impact reviewed]")
	}
	q := url.Values{}
	for key, value := range opt.flags {
		if key == "credential" || key == "client-dir" {
			continue
		}
		if key == "cursor" && a[1] != "report" && value != "" {
			q.Set(key, value)
			continue
		}
		if key == "impact" && a[1] == "members" && value == "reviewed" {
			q.Set(key, value)
			continue
		}
		return "", invalid("flag is unsupported for scan read: --" + key)
	}
	resource := a[1]
	if resource == "report" {
		resource = "maintenance-report"
	}
	route := "/api/v1/jobs/" + url.PathEscape(a[2]) + "/" + resource
	if len(q) > 0 {
		route += "?" + q.Encode()
	}
	return route, nil
}
