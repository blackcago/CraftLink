package main

import "strings"

// The key stays private to the protocol. Both peers bind services to loopback.
func endpoint(k string) string {
	_, p, _ := strings.Cut(k, "/")
	return "127.0.0.1:" + p
}
func serviceText(k string) string {
	proto, _, _ := strings.Cut(k, "/")
	return endpoint(k) + "    " + strings.ToUpper(proto)
}
func serviceRows(keys []string) []string {
	rows := make([]string, len(keys))
	for i, k := range keys {
		rows[i] = serviceText(k)
	}
	return rows
}
func linkText(local, remote string) string {
	return serviceText(local) + "     →     у друга  " + endpoint(remote)
}
